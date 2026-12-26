package clientcmd_e2e

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

func TestAgentRestart(t *testing.T) {
	t.Parallel()
	root := projectRoot(t)
	binary := buildClient(t, root, "-X main.version=v1.2.3")

	t.Run("撤权下线仍持锁时启动不能接受旧回执", func(t *testing.T) {
		t.Parallel()
		resume := make(chan struct{})
		var held atomic.Bool
		c := newAgentWithTransport(t, binary, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/offline") && !held.Swap(true) {
					select {
					case <-resume:
					case <-r.Context().Done():
					}
				}
				next.ServeHTTP(w, r)
			})
		})
		c.start(t)
		old := c.read().BootID
		if err := os.Remove(filepath.Join(c.dir, "autostart")); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, held.Load)
		out, err := c.command(t.Context(), "agent", "start").CombinedOutput()
		close(resume)
		if err == nil || strings.Contains(string(out), "已连接") || c.registered.Load() != 1 {
			t.Fatalf("旧世代仍被确认：%v %s", err, out)
		}
		waitAgent(t, func() bool { return strings.Contains(c.run(t, "status", true), "已停止") })
		assertAgentText(t, c.start(t), "已连接")
		if c.read().BootID == old {
			t.Fatal("重试没有产生新批次")
		}
	})

	for _, mode := range []string{"同进程", "不同进程", "错误批次", "未排空", "已停止", "已撤权", "已换号"} {
		t.Run("旧版exec交接"+mode, func(t *testing.T) {
			t.Parallel()
			legacyExec(t, newAgentCLI(t, binary), mode)
		})
	}

	t.Run("交接下线期间配置改变不得自动连接新账号", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer other.Close()
		entered, resume := make(chan struct{}), make(chan struct{})
		c := newAgentWithTransport(t, binary, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/offline") {
					close(entered)
					select {
					case <-resume:
					case <-r.Context().Done():
					}
				}
				next.ServeHTTP(w, r)
			})
		})
		c.start(t)
		restart := c.command(t.Context(), "agent", "restart")
		if err := restart.Start(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-t.Context().Done():
			t.Fatal("offline was not sent")
		}
		c.save(t, other.URL, "private-new-key")
		close(resume)
		if err := restart.Wait(); err == nil || requests.Load() != 0 {
			t.Fatalf("identity changed during handover: err=%v requests=%d", err, requests.Load())
		}
	})

	t.Run("下线暂时失败时先重试再换版", func(t *testing.T) {
		t.Parallel()
		var dropped atomic.Bool
		c := newAgentWithTransport(t, binary, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/offline") && !dropped.Swap(true) {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		c.start(t)
		first := c.read()
		c.registerGate <- struct{}{}
		assertAgentText(t, c.run(t, "restart", true), "已重启")
		assertReplacement(t, c, first, "v1.2.3")
	})

	t.Run("派单回执丢失时仍重放原请求", func(t *testing.T) {
		t.Parallel()
		var polls atomic.Int32
		var replayed atomic.Bool
		firstRequest := make(chan []byte, 1)
		resume := make(chan struct{})
		c := newAgentWithTransport(t, binary, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/poll") {
					switch polls.Add(1) {
					case 1:
						firstRequest <- readPoll(t, r)
						select {
						case <-resume:
						case <-r.Context().Done():
						}
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					case 2:
						var first, retry map[string]sonic.NoCopyRawMessage
						if sonic.Unmarshal(<-firstRequest, &first) == nil && sonic.Unmarshal(readPoll(t, r), &retry) == nil {
							first["receiptOnly"] = sonic.NoCopyRawMessage("true")
							replayed.Store(reflect.DeepEqual(first, retry))
						}
					}
				}
				next.ServeHTTP(w, r)
			})
		})
		c.start(t)
		waitAgent(t, func() bool { return len(firstRequest) == 1 })
		c.offerTask.Store(true)
		c.registerGate <- struct{}{}
		restart := c.command(t.Context(), "agent", "restart")
		if err := restart.Start(); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { return c.read().RestartPending })
		close(resume)
		if err := restart.Wait(); err != nil || !replayed.Load() {
			t.Fatalf("lost unconfirmed poll during reload: %v", err)
		}
	})

	legacyRestart := func(t *testing.T, reauthorized bool) {
		t.Helper()
		c := newAgentCLI(t, binary)
		c.start(t)
		first := c.read()
		markerPath := filepath.Join(c.dir, "autostart")
		authorization, err := os.ReadFile(markerPath)
		if err != nil {
			t.Fatal(err)
		}
		c.run(t, "stop", true)
		// v0.3.3 只监听 stop-<boot>；分别覆盖旧空标记和已重新授权两种情况。
		if !reauthorized {
			authorization = nil
		}
		if err := atomicfile.Write(markerPath, authorization, 0o600); err != nil {
			t.Fatal(err)
		}
		lock, err := os.Open(filepath.Join(c.dir, "daemon.lock"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = lock.Close() }()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(c.dir, "status.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var legacy agent.Status
		if err := sonic.Unmarshal(raw, &legacy); err != nil {
			t.Fatal(err)
		}
		legacy.CanRestart, legacy.Version, legacy.GrantID = false, "v0.3.3", ""
		publish := func(active int) {
			t.Helper()
			legacy.Active = active
			data, err := sonic.Marshal(legacy)
			if err != nil || atomicfile.Write(path, data, 0o600) != nil {
				t.Fatal("cannot publish legacy status")
			}
		}
		publish(1)
		c.save(t, c.server.URL, "private-new-key")
		assertAgentText(t, c.run(t, "restart", false), "配置已改变")
		if after, err := os.ReadFile(markerPath); err != nil || !bytes.Equal(after, authorization) {
			t.Fatal("不能迁移到未确认的账号")
		}
		c.save(t, c.server.URL, daemonTestKey)
		assertAgentText(t, c.run(t, "restart", true), "已安排重启")
		marker := filepath.Join(c.dir, "stop-"+first.BootID)
		waitAgent(t, func() bool { _, err := os.Stat(filepath.Join(c.dir, "restart-"+first.BootID)); return err == nil })
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("stopped a busy legacy Agent")
		}
		publish(0)
		waitAgent(t, func() bool { _, err := os.Stat(marker); return err == nil })
		c.registerGate <- struct{}{}
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
			t.Fatal(err)
		}
		assertReplacement(t, c, first, "v1.2.3")
	}
	t.Run("旧版本在任务结束后按批次停止并迁移", func(t *testing.T) {
		t.Parallel()
		legacyRestart(t, true)
	})
	t.Run("旧版空标记核实身份后停止并迁移", func(t *testing.T) {
		t.Parallel()
		legacyRestart(t, false)
	})

	t.Run("重启后注册失败不报成功", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		c.start(t)
		c.reject.Store(true)
		out := c.run(t, "restart", false)
		if strings.Contains(out, "已重启") || c.registered.Load() != 2 {
			t.Fatalf("unexpected restart result: %s", out)
		}
	})

	t.Run("注册中显式停止不触发监督者重试", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		enableTestAutostart(t, c)
		service := c.foregroundCommand(t.Context(), "agent", "start")
		if err := service.Start(); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { return c.registered.Load() == 1 })
		c.run(t, "stop", true)
		if err := service.Wait(); err != nil {
			t.Fatalf("stop during register should exit 0: %v", err)
		}
	})

	t.Run("已停止时显式启动，同版本也切换批次", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		c.registerGate <- struct{}{}
		assertAgentText(t, c.run(t, "restart", true), "权限", "已连接")
		first := c.read()
		c.registerGate <- struct{}{}
		assertAgentText(t, c.run(t, "restart", true), "已重启", "v1.2.3")
		assertReplacement(t, c, first, "v1.2.3")
	})

	t.Run("等待任务终态回执时只续租，重复请求合并", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		first := startBusyAgent(t, c)
		for range 2 {
			assertAgentText(t, c.run(t, "restart", true), "已安排重启")
		}
		waitAgent(t, func() bool { return c.drainHeartbeat.Load() && c.read().RestartPending })
		assertAgentText(t, c.run(t, "status", true), "已安排重启")
		if c.offline.Load() != 0 || c.read().BootID != first.BootID {
			t.Fatal("restarted before terminal acknowledgement")
		}
		c.registerGate <- struct{}{}
		c.releaseAck()
		assertReplacement(t, c, first, "v1.2.3")
	})

	t.Run("stop 取消排队重启并保留停止意图", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		startBusyAgent(t, c)
		assertAgentText(t, c.run(t, "restart", true), "已安排重启")
		waitAgent(t, func() bool { return c.read().RestartPending })
		stop := c.command(t.Context(), "agent", "stop")
		if err := stop.Start(); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { _, err := os.Stat(filepath.Join(c.dir, "autostart")); return os.IsNotExist(err) })
		c.releaseAck()
		if err := stop.Wait(); err != nil {
			t.Fatal(err)
		}
		assertAgentText(t, c.run(t, "status", true), "已停止")
		if c.registered.Load() != 1 {
			t.Fatal("explicit stop allowed another registration")
		}
	})

	t.Run("更新真实二进制后自动切换且不中断任务", func(t *testing.T) {
		t.Parallel()
		installed := buildClient(t, root, "-X main.version=v1.2.3")
		c := newAgentCLI(t, installed)
		latest, err := os.ReadFile(buildClient(t, root, "-X main.version=v1.2.4"))
		if err != nil {
			t.Fatal(err)
		}
		archive, checksum := releaseArchive(t, latest)
		server := newReleaseServer(t, "v1.2.4", archive, checksum)
		first := startBusyAgent(t, c)
		c.upgraded.Store(true)
		update := c.command(t.Context(), "update")
		update.Env = append(update.Env, constant.ArisClientUpdateBaseURLEnv+"="+server.URL)
		if out, err := update.CombinedOutput(); err != nil {
			t.Fatalf("update: %v %s", err, out)
		}
		waitAgent(t, func() bool { return c.drainHeartbeat.Load() && c.read().RestartPending })
		if c.read().BootID != first.BootID || c.offline.Load() != 0 {
			t.Fatal("upgrade interrupted an active task")
		}
		c.registerGate <- struct{}{}
		c.releaseAck()
		assertReplacement(t, c, first, "v1.2.4")
	})
}

// 让 shell 发布 v0.3.4 所有的交接证据后原地 exec，PID 由实际启动的测试进程提供。
func legacyExec(t *testing.T, c *agentCLI, mode string) {
	t.Helper()
	c.start(t)
	c.run(t, "stop", true)
	path := filepath.Join(c.dir, "status.json")
	raw, err := os.ReadFile(path)
	var old agent.Status
	if err != nil || sonic.Unmarshal(raw, &old) != nil {
		t.Fatal("缺少原批次状态")
	}
	marker := filepath.Join(c.dir, "autostart")
	if mode != "已撤权" {
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "已停止" {
		if err := os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "已换号" {
		c.save(t, c.server.URL, "private-replaced")
	}
	if mode == "错误批次" {
		if err := os.WriteFile(filepath.Join(c.dir, "daemon.lock"), []byte(daemonTestTask), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := c.foregroundCommand(t.Context(), "agent", "start")
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `read -r ready || exit 1; exec "$@"`, "sh", c.binary, "agent", "start")
	cmd.Dir, cmd.Env = base.Dir, base.Env
	cmd.Env = append(cmd.Env, "ARIS_AGENT_RESTART_BOOT="+old.BootID)
	var out bytes.Buffer
	cmd.Stderr = &out
	gate, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.reject.Store(true) // 收到注册即返回 401，防止错误放行路径挂住。
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if mode == "不同进程" {
		pid = os.Getpid()
	}
	data, err := sonic.Marshal(map[string]any{
		"bootId": old.BootID, "configId": old.ConfigID, "pid": pid, "cwd": old.CWD, "version": "v0.3.4",
		"canRestart": true, "restartPending": mode != "未排空", "lastHeartbeat": old.LastHeartbeat,
	})
	if err != nil || atomicfile.Write(path, data, 0o600) != nil {
		t.Fatal("无法发布旧版状态")
	}
	if _, err := io.WriteString(gate, "ready\n"); err != nil {
		t.Fatal(err)
	}
	_ = gate.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err, out.String())
	}
	grant, err := os.ReadFile(marker)
	if mode == "同进程" {
		if err != nil || len(grant) == 0 || c.registered.Load() != 2 {
			t.Fatal("已核实的 exec 未迁移空授权并尝试注册")
		}
		return
	}
	if len(grant) != 0 || c.registered.Load() != 1 || !strings.Contains(out.String(), "aris agent start") {
		t.Fatalf("不安全交接未拒绝或未提示手动启动：%d %q", c.registered.Load(), out.String())
	}
}

func readPoll(t *testing.T, r *http.Request) []byte {
	t.Helper()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Error(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return data
}

func startBusyAgent(t *testing.T, c *agentCLI) localStatus {
	t.Helper()
	c.holdEvents.Store(true)
	t.Cleanup(c.releaseAck)
	c.offerTask.Store(true)
	c.start(t)
	waitAgent(t, func() bool { return c.read().Active == 1 })
	return c.read()
}

func assertReplacement(t *testing.T, c *agentCLI, first localStatus, version string) {
	t.Helper()
	waitAgent(t, func() bool {
		s := c.read()
		return s.BootID != "" && s.BootID != first.BootID && s.Connected && !s.RestartPending && s.Version == version
	})
	if c.read().CWD != first.CWD || c.registered.Load() != 2 || c.offline.Load() != 1 {
		t.Fatalf("unexpected handover: registered=%d offline=%d", c.registered.Load(), c.offline.Load())
	}
	assertAgentText(t, c.run(t, "status", true), "已连接", version)
}

func TestAgentLaunchDelay(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchctl is macOS-only")
	}
	t.Parallel()
	c := newAgentCLI(t, buildClient(t, projectRoot(t), "-X main.version=v1.2.3"))
	// 只记录调度请求。由测试控制前台进程何时获得守护锁，不调用系统 launchctl。
	shim := `#!/bin/sh
if [ "$1" = print ]; then exit 0; fi
echo "$@" > "$HOME/request"
`
	if err := os.WriteFile(filepath.Join(c.home, "bin", "launchctl"), []byte(shim), 0o700); err != nil { //nolint:gosec // 仅在隔离的 PATH 内执行模拟调度器。
		t.Fatal(err)
	}
	start := c.command(t.Context(), "agent", "start")
	if err := start.Start(); err != nil {
		t.Fatal(err)
	}
	var request []byte
	waitAgent(t, func() bool {
		request, _ = os.ReadFile(filepath.Join(c.home, "request"))
		return len(request) != 0
	})
	if strings.Contains(string(request), "-k") {
		_ = start.Wait()
		t.Fatalf("start must not kill the active service: %s", request)
	}
	c.registerGate <- struct{}{}
	service := c.foregroundCommand(t.Context(), "agent", "start")
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	if err := start.Wait(); err != nil || !c.read().Connected {
		t.Fatalf("start missed service registration: %v", err)
	}
	c.run(t, "stop", true)
	if err := service.Wait(); err != nil {
		t.Fatal(err)
	}
	// 调度成功不等价于注册成功。即便进程在两次轮询之间退出，也要识别失败。
	if err := os.Remove(filepath.Join(c.home, "request")); err != nil {
		t.Fatal(err)
	}
	c.reject.Store(true)
	restart := c.command(t.Context(), "agent", "restart")
	if err := restart.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { _, err := os.Stat(filepath.Join(c.home, "request")); return err == nil })
	if err := c.foregroundCommand(t.Context(), "agent", "start").Run(); err != nil {
		t.Fatal(err)
	}
	if err := restart.Wait(); err == nil || c.registered.Load() != 2 {
		t.Fatalf("refused launchd registration: %v", err)
	}
}
