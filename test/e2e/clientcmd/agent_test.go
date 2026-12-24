package clientcmd_e2e

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

const daemonTestKey = "test-only-aris-key"

type agentCLI struct {
	binary, home, dir string
	server            *httptest.Server
	registered        atomic.Int32
	polls             atomic.Int32
	offline           atomic.Int32
	reject            atomic.Bool
	disconnect        atomic.Bool
	blockPoll         atomic.Bool
	registerGate      chan struct{}
}

type localStatus struct {
	PID       int       `json:"pid"`
	BootID    string    `json:"bootId"`
	CWD       string    `json:"cwd"`
	Connected bool      `json:"connected"`
	Heartbeat time.Time `json:"lastHeartbeat"`
	Sync      time.Time `json:"lastSync"`
	Pi        struct {
		Skipped int `json:"skipped"`
	} `json:"pi"`
}

func TestAgentDaemon(t *testing.T) {
	t.Parallel()
	binary := buildClient(t, projectRoot(t), "-X main.version=v1.2.3")
	for name, check := range map[string]func(*testing.T, *agentCLI){
		"设备文件损坏及时退出":   agentInvalidDevice,
		"不合法地址不显示凭据":   agentInvalidURL,
		"父进程退出打断设备锁等待": agentParentBlocked,
		"停止打断设备锁等待":    agentStopBlocked,
		"设备锁释放前已请求停止":  agentStopBeforeRegister,
		"停止打断注册":       agentStopRegister,
		"停止打断父进程确认等待":  agentStopConfirm,
		"锁文件被替换后下线":    agentLockReplaced,
		"锁内批次被改写后下线":   agentLockOverwritten,
		"启动过程中配置切换":    agentConfigRace,
		"注册期间启动目录被替换":  agentStartDirRace,
		"旧账号持锁不能确认新启动": agentOldConfig,
		"停止标志阻止重复启动":   agentStopping,
		"损坏的陈旧锁可以重建":   agentStaleLock,
		"停止长轮询时回收扫描进程": agentCancelScan,
		"显式启动和原有状态":    agentInit,
		"终端退出后重连与重复启停": agentLifecycle,
		"注册失败与脱敏":      agentDenied,
		"启动超时回收子进程":    agentTimeout,
		"父进程退出不接单":     agentParentExit,
		"并发启动只注册一次":    agentConcurrentStart,
		"停止标志只针对当前批次":  agentStale,
		"配置切换不转发到新地址":  agentConfigChange,
		"拒绝不安全的锁文件":    agentLockSymlink,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			check(t, newAgentCLI(t, binary))
		})
	}
}

func newAgentCLI(t *testing.T, binary string) *agentCLI {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &agentCLI{binary: binary, home: home, dir: filepath.Join(home, ".aris", "agent"), registerGate: make(chan struct{}, 1)}
	for _, dir := range []string{"bin", "work"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("fixtures/requests/register.json")
	if err != nil {
		t.Fatal(err)
	}
	var want wire.RegisterInput
	if err := sonic.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	want.Name, err = os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	want.OS, want.Arch = runtime.GOOS, runtime.GOARCH
	c.server = httptest.NewServer(c.handler(t, want))
	t.Cleanup(c.server.Close)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 12*time.Second)
		defer cancel()
		_ = c.command(ctx, "agent", "stop").Run()
	})
	c.save(t, c.server.URL, daemonTestKey)
	return c
}

func (c *agentCLI) handler(t *testing.T, want wire.RegisterInput) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/api/cli/v1/aris/client/check" {
			return
		}
		body := checkAgentRequest(t, r)
		if body == nil {
			return
		}
		revisions := map[string]int64{"codex": 0, "pi": 0}
		var reply any
		switch r.URL.Path {
		case "/api/cli/v1/agent/register":
			c.registered.Add(1)
			checkRegistration(t, body, want)
			if c.reject.Load() {
				http.Error(w, "private-error", http.StatusUnauthorized)
				return
			}
			if !c.awaitRegistration(t, r) {
				return
			}
			reply = wire.RegisterResult{MachineID: strings.Repeat("a", 64), ServerTime: time.Now(),
				HeartbeatSeconds: 15, OfflineSeconds: 60, CatalogRevisions: revisions}
		case "/api/cli/v1/agent/poll":
			c.polls.Add(1)
			if c.disconnect.Load() {
				http.Error(w, "private-error", http.StatusServiceUnavailable)
				return
			}
			if c.blockPoll.Load() {
				<-r.Context().Done()
				return
			}
			reply = wire.PollResult{ServerTime: time.Now(), Leases: []wire.Lease{}, CatalogRevisions: revisions}
		case "/api/cli/v1/agent/report":
			var in wire.ReportInput
			if err := sonic.Unmarshal(body, &in); err != nil {
				t.Error(err)
			}
			reply = wire.ReportResult{Generation: in.Generation, NextPart: in.Part + 1, Committed: in.Part+1 == in.Parts}
		case "/api/cli/v1/agent/offline":
			c.offline.Add(1)
			reply = wire.OfflineResult{Offline: true}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		data, err := sonic.Marshal(reply)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(data)
	})
}

func checkAgentRequest(t *testing.T, r *http.Request) []byte {
	t.Helper()
	if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+daemonTestKey || r.Header.Get("X-Aris-Device") == "" {
		t.Errorf("unexpected identity at %s", r.URL.Path)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil
	}
	if strings.Contains(string(body), "private-") {
		t.Error("sensitive metadata sent")
	}
	return body
}

func checkRegistration(t *testing.T, body []byte, want wire.RegisterInput) {
	t.Helper()
	var in wire.RegisterInput
	if err := sonic.Unmarshal(body, &in); err != nil || !wire.ValidTaskID(in.BootID) {
		t.Error("invalid boot")
	}
	want.BootID = in.BootID
	if in != want {
		t.Error("unexpected registration fields")
	}
}

func (c *agentCLI) awaitRegistration(t *testing.T, r *http.Request) bool {
	t.Helper()
	select {
	case <-r.Context().Done():
		return false
	case <-c.registerGate:
		return true
	case <-t.Context().Done():
		return false
	}
}

func (c *agentCLI) save(t *testing.T, host, key string) {
	t.Helper()
	store := config.NewStore(config.Paths{Root: filepath.Join(c.home, ".aris")})
	if err := store.Save(t.Context(), config.Config{Host: host, APIKey: key}); err != nil {
		t.Fatal(err)
	}
}

func (c *agentCLI) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, args...)
	cmd.Dir = filepath.Join(c.home, "work")
	cmd.Env = []string{"HOME=" + c.home, "PATH=.:" + filepath.Join(c.home, "bin"), "ARIS_NO_UPDATE_CHECK=1"}
	cmd.WaitDelay = time.Second
	return cmd
}

func (c *agentCLI) run(t *testing.T, action string, success bool) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	out, err := c.command(ctx, "agent", action).CombinedOutput()
	if (err == nil) != success || ctx.Err() != nil {
		t.Fatalf("agent %s: %v %s", action, err, out)
	}
	return string(out)
}

func (c *agentCLI) start(t *testing.T) string {
	t.Helper()
	c.registerGate <- struct{}{}
	return c.run(t, "start", true)
}

func (c *agentCLI) read() localStatus {
	raw, err := os.ReadFile(filepath.Join(c.dir, "status.json"))
	var status localStatus
	if err == nil && sonic.Unmarshal(raw, &status) == nil {
		return status
	}
	return localStatus{}
}

func waitAgent(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.After(6 * time.Second)
	tick := time.Tick(25 * time.Millisecond)
	for !check() {
		select {
		case <-deadline:
			t.Fatal("daemon did not reach expected state")
		case <-tick:
		}
	}
}

func assertAgentText(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, value := range want {
		if !strings.Contains(out, value) {
			t.Fatalf("missing %q in %q", value, out)
		}
	}
	if strings.Contains(out, daemonTestKey) || strings.Contains(out, "private-") {
		t.Fatal("sensitive output")
	}
}

func agentInit(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Remove(filepath.Join(c.home, ".aris", "config.json")); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.run(t, "start", false), "aris init")
	c.terminal(t, true)
	out, err := c.command(t.Context(), "status", "--json").Output()
	var current map[string]any
	if err != nil || sonic.Unmarshal(out, &current) != nil {
		t.Fatalf("status --json: %v %s", err, out)
	}
	if current["host"] != c.server.URL || current["authOk"] != true || current["serverOk"] != true || current["agent"] != nil {
		t.Fatalf("ordinary status changed: %s", out)
	}
	if _, err := os.Stat(c.dir); !errors.Is(err, os.ErrNotExist) || c.registered.Load() != 0 {
		t.Error("init started the agent")
	}
}

func agentLifecycle(t *testing.T, c *agentCLI) {
	t.Helper()
	// 当前目录是相对 PATH 项，不能执行该目录下的工具。
	if err := os.WriteFile(filepath.Join(c.home, "work", "codex"), []byte("#!/bin/sh\n: > ran\n"), 0o700); err != nil { //nolint:gosec // 隔离的可执行夹具。
		t.Fatal(err)
	}
	c.disconnect.Store(true)
	c.registerGate <- struct{}{}
	out := c.terminal(t, false)
	assertAgentText(t, out, c.server.URL, "已连接", "权限", "aris agent stop", "未发现")
	waitAgent(t, func() bool { return c.polls.Load() > 0 && !c.read().Connected && !c.read().Sync.IsZero() })
	first := c.read()
	group, err := syscall.Getpgid(first.PID)
	if first.PID <= 0 || group != first.PID || err != nil || !wire.ValidTaskID(first.BootID) || first.CWD != filepath.Join(c.home, "work") {
		t.Fatalf("daemon was not detached: %+v %v", first, err)
	}
	assertAgentText(t, c.run(t, "status", true), "运行中", "重连", first.CWD, "心跳", "活动任务", "Codex", "Pi")
	assertAgentText(t, c.run(t, "start", true), "运行中")
	if c.registered.Load() != 1 || c.read().BootID != first.BootID {
		t.Fatal("duplicate daemon")
	}
	c.disconnect.Store(false)
	waitAgent(t, func() bool {
		return c.polls.Load() > 1 && c.read().Heartbeat.After(first.Heartbeat) && c.read().Connected
	})
	if _, err := os.Stat(filepath.Join(first.CWD, "ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("ran untrusted tool")
	}
	for _, name := range []string{"status.json", "daemon.lock"} {
		info, err := os.Lstat(filepath.Join(c.dir, name))
		if err != nil || info.Mode() != 0o600 {
			t.Fatalf("invalid %s permissions: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(c.dir, "status.json"))
	device, deviceErr := os.ReadFile(filepath.Join(c.dir, "device"))
	if err != nil || deviceErr != nil || strings.Contains(string(raw), base64.RawURLEncoding.EncodeToString(device)) {
		t.Fatal("unsafe status")
	}
	assertAgentText(t, string(raw), first.BootID)
	c.run(t, "stop", true)
	c.run(t, "stop", true)
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if c.offline.Load() != 1 {
		t.Fatalf("offline calls: %d", c.offline.Load())
	}
}

func agentInvalidDevice(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "device"), []byte("private-invalid-device"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := c.run(t, "start", false)
	assertAgentText(t, out, "文件权限")
	if c.registered.Load() != 0 {
		t.Error("registered invalid device")
	}
}

func agentInvalidURL(t *testing.T, c *agentCLI) {
	t.Helper()
	c.save(t, "http://private-user:private-password@example.invalid", daemonTestKey)
	out := c.run(t, "start", false)
	assertAgentText(t, out, "地址", "aris init")
	if _, err := os.Stat(filepath.Join(c.dir, "device")); !errors.Is(err, os.ErrNotExist) {
		t.Error("created device for invalid configuration")
	}
}

func agentDenied(t *testing.T, c *agentCLI) {
	t.Helper()
	c.reject.Store(true)
	out := c.run(t, "start", false)
	assertAgentText(t, out, c.server.URL, "认证")
	if strings.Contains(out, "已连接") || c.registered.Load() != 1 {
		t.Fatal("wrong register result")
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
}

func holdAgentDir(t *testing.T, c *agentCLI) *os.File {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return dir
}

func agentParentBlocked(t *testing.T, c *agentCLI) {
	t.Helper()
	holdAgentDir(t, c)
	cmd, _ := startWhileBlocked(t, c)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected interrupted parent")
	}
	waitAgent(t, func() bool { return strings.Contains(c.run(t, "status", true), "已停止") })
	if c.registered.Load() != 0 {
		t.Fatal("orphan tried to register")
	}
}

func startWhileBlocked(t *testing.T, c *agentCLI) (cmd *exec.Cmd, boot string) {
	t.Helper()
	cmd = c.command(t.Context(), "agent", "start")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool {
		raw, _ := os.ReadFile(filepath.Join(c.dir, "daemon.lock"))
		boot = string(raw)
		return wire.ValidTaskID(boot)
	})
	return cmd, boot
}

func stopDuringStart(t *testing.T, c *agentCLI, cmd *exec.Cmd) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err := c.command(ctx, "agent", "stop").Run()
	if err != nil {
		_ = cmd.Process.Kill()
	}
	if startErr := cmd.Wait(); err != nil || startErr == nil || c.polls.Load() != 0 {
		t.Fatalf("stop failed during startup: stop %v, start %v, polls %d", err, startErr, c.polls.Load())
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
}

func agentStopBlocked(t *testing.T, c *agentCLI) {
	t.Helper()
	holdAgentDir(t, c)
	cmd, _ := startWhileBlocked(t, c)
	stopDuringStart(t, c, cmd)
	if c.registered.Load() != 0 {
		t.Fatal("registered while waiting for device lock")
	}
}

func agentStopBeforeRegister(t *testing.T, c *agentCLI) {
	t.Helper()
	dir := holdAgentDir(t, c)
	c.registerGate <- struct{}{}
	cmd, boot := startWhileBlocked(t, c)
	if err := os.WriteFile(filepath.Join(c.dir, "stop-"+boot), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || c.registered.Load() != 0 {
		t.Fatalf("registered after stop: start %v, registrations %d", err, c.registered.Load())
	}
}

func agentStopRegister(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd, _ := startWhileBlocked(t, c)
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	stopDuringStart(t, c, cmd)
}

func agentStopConfirm(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd, _ := startWhileBlocked(t, c)
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	if err := cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGCONT)
		if err := cmd.Wait(); err == nil {
			t.Error("parent acknowledged stopped daemon")
		}
	}()
	c.registerGate <- struct{}{}
	waitAgent(t, func() bool { return c.read().PID > 0 })
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := c.command(ctx, "agent", "stop").Run(); err != nil {
		t.Fatal(err)
	}
	if c.polls.Load() != 0 || c.offline.Load() != 1 {
		t.Fatalf("polls %d, offline %d", c.polls.Load(), c.offline.Load())
	}
}

func startBeforeLockChange(t *testing.T, c *agentCLI) localStatus {
	t.Helper()
	c.blockPoll.Store(true)
	c.start(t)
	waitAgent(t, func() bool { return c.polls.Load() > 0 })
	old := c.read()
	t.Cleanup(func() {
		if c.offline.Load() == 0 {
			_ = os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600)
			waitAgent(t, func() bool { return c.offline.Load() > 0 })
		}
	})
	return old
}

func agentLockOverwritten(t *testing.T, c *agentCLI) {
	t.Helper()
	startBeforeLockChange(t, c)
	if err := os.WriteFile(filepath.Join(c.dir, "daemon.lock"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool {
		out, err := c.command(t.Context(), "agent", "status").Output()
		return c.offline.Load() == 1 && err == nil && strings.Contains(string(out), "已停止")
	})
}

func agentLockReplaced(t *testing.T, c *agentCLI) {
	t.Helper()
	old := startBeforeLockChange(t, c)
	lock := filepath.Join(c.dir, "daemon.lock")
	if err := os.Rename(lock, lock+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte(old.BootID), 0o600); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	waitAgent(t, func() bool { return c.offline.Load() == 1 && c.polls.Load() == 2 })
	if current := c.read(); current.BootID == old.BootID || current.PID == old.PID {
		t.Fatal("old daemon overwrote new status")
	}
	assertAgentText(t, c.run(t, "status", true), "运行中")
	c.run(t, "stop", true)
	if c.offline.Load() != 2 {
		t.Fatal("replacement daemon failed to stop")
	}
}

func agentTimeout(t *testing.T, c *agentCLI) {
	t.Helper()
	dir := holdAgentDir(t, c)
	before := time.Now()
	assertAgentText(t, c.run(t, "start", false), "超时")
	if time.Since(before) < 9*time.Second {
		t.Fatal("did not wait for startup deadline")
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if c.registered.Load() != 0 {
		t.Fatal("orphan registered after timeout")
	}
}

func agentParentExit(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd := c.command(t.Context(), "agent", "start")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected interrupted parent")
	}
	c.registerGate <- struct{}{}
	waitAgent(t, func() bool { return strings.Contains(c.run(t, "status", true), "已停止") })
	if c.polls.Load() != 0 {
		t.Fatal("orphan accepted work")
	}
}

func agentConcurrentStart(t *testing.T, c *agentCLI) {
	t.Helper()
	one := c.command(t.Context(), "agent", "start")
	if err := one.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	two := c.command(t.Context(), "agent", "start")
	if err := two.Start(); err != nil {
		t.Fatal(err)
	}
	c.registerGate <- struct{}{}
	if err := one.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := two.Wait(); err != nil {
		t.Fatal(err)
	}
	if c.registered.Load() != 1 {
		t.Fatal("duplicate registration")
	}
}

func agentStale(t *testing.T, c *agentCLI) {
	t.Helper()
	c.start(t)
	old := c.read()
	c.run(t, "stop", true)
	unrelated := exec.CommandContext(t.Context(), "/bin/cat")
	input, err := unrelated.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := unrelated.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close(); _ = unrelated.Wait() }()
	old.PID = unrelated.Process.Pid
	raw, err := sonic.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "status.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c.run(t, "stop", true)
	c.disconnect.Store(true)
	c.start(t)
	boot := c.read().BootID
	if !wire.ValidTaskID(boot) || boot == old.BootID {
		t.Fatal("stale boot reused")
	}
	if err := os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	count := c.polls.Load()
	waitAgent(t, func() bool { return c.polls.Load() > count })
	current := c.read()
	if err := unrelated.Process.Signal(syscall.Signal(0)); err != nil || current.BootID != boot || current.PID <= 1 {
		t.Fatal("wrong process stopped")
	}
	if err := syscall.Kill(current.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.offline.Load() == 2 })
	c.run(t, "stop", true)
}

func agentConfigChange(t *testing.T, c *agentCLI) {
	t.Helper()
	tool := []byte("#!/bin/sh\necho private-stderr >&2\necho 1.5.0\n")
	if err := os.WriteFile(filepath.Join(c.home, "bin", "pi"), tool, 0o700); err != nil { //nolint:gosec // 受控测试工具。
		t.Fatal(err)
	}
	nativeDir := filepath.Join(c.home, ".pi", "agent", "sessions", "work")
	if err := os.MkdirAll(nativeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(nativeDir, "private-session.jsonl")
	if err := os.WriteFile(path, []byte("private-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.start(t), "Pi")
	waitAgent(t, func() bool { return c.polls.Load() > 0 && c.read().Pi.Skipped == 1 })
	assertAgentText(t, c.run(t, "status", true), "Pi", "跳过 1")
	var requests atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer other.Close()
	c.save(t, other.URL, "private-new-key")
	waitAgent(t, func() bool { return c.offline.Load() == 1 })
	c.run(t, "stop", true)
	if requests.Load() != 0 {
		t.Error("agent used the new credentials")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "private-content\n" {
		t.Fatal("native file was modified")
	}
}

// 使用独立伪终端。script 退出后终端关闭，后续心跳只能由独立会话发出。
func (c *agentCLI) terminal(t *testing.T, init bool) string {
	t.Helper()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	args := []string{"-q", "/dev/null", c.binary, "agent", "start"}
	action := `exec "$ARIS_TEST_CLIENT" agent start`
	if init {
		args = []string{"-q", "/dev/null", c.binary, "init", "--host", c.server.URL}
		action = `exec "$ARIS_TEST_CLIENT" init --host "$ARIS_TEST_HOST"`
	}
	if runtime.GOOS == "linux" {
		args = []string{"-qec", action, "/dev/null"}
	}
	cmd := exec.CommandContext(ctx, script, args...)
	base := c.command(ctx)
	cmd.Env = base.Env
	cmd.Env = append(cmd.Env, "SHELL=/bin/sh", "TERM=dumb", "ARIS_TEST_CLIENT="+c.binary, "ARIS_TEST_HOST="+c.server.URL)
	if init {
		cmd.Env = append(cmd.Env, "ARIS_API_KEY="+daemonTestKey)
	}
	cmd.Dir = base.Dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("terminal: %v %s", err, out)
	}
	return string(out)
}

func agentConfigRace(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd := c.command(t.Context(), "agent", "start")
	output, err := os.CreateTemp(c.home, "notice")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	cmd.Stdout = output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	notice, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	c.save(t, c.server.URL, "private-replaced")
	c.registerGate <- struct{}{}
	if err := cmd.Wait(); err == nil {
		t.Fatal("accepted registration with a changed configuration")
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if c.polls.Load() != 0 || c.offline.Load() != 1 {
		t.Fatalf("polls %d, offline %d", c.polls.Load(), c.offline.Load())
	}
	assertAgentText(t, string(notice), c.server.URL, "权限", "aris agent stop")
}

func agentStartDirRace(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd, _ := startWhileBlocked(t, c)
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	if err := os.Rename(cmd.Dir, cmd.Dir+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cmd.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c.registerGate <- struct{}{}
	if err := cmd.Wait(); err == nil || c.polls.Load() != 0 || c.offline.Load() != 1 {
		t.Fatalf("启动目录已替换，start %v，poll %d，offline %d", err, c.polls.Load(), c.offline.Load())
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
}

// 暂停测试自己启动的守护进程，固定配置变化到原批次释放锁之间的窗口。
func holdRunningAgent(t *testing.T, c *agentCLI) localStatus {
	t.Helper()
	c.start(t)
	waitAgent(t, func() bool { return c.polls.Load() > 0 })
	old := c.read()
	if old.PID <= 1 || syscall.Kill(old.PID, syscall.SIGSTOP) != nil {
		t.Fatal("无法暂停测试进程")
	}
	t.Cleanup(func() { _ = syscall.Kill(old.PID, syscall.SIGCONT) })
	return old
}

func agentOldConfig(t *testing.T, c *agentCLI) {
	t.Helper()
	holdRunningAgent(t, c)
	c.save(t, c.server.URL, "private-different-key")
	assertAgentText(t, c.run(t, "start", false), "重试")
	if c.registered.Load() != 1 {
		t.Fatal("旧进程未退出前不能重复注册")
	}
}

func agentStopping(t *testing.T, c *agentCLI) {
	t.Helper()
	old := holdRunningAgent(t, c)
	if err := os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.run(t, "start", false), "重试")
}

func agentStaleLock(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "daemon.lock"), []byte(strings.Repeat("old", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	c.run(t, "stop", true)
}

func agentCancelScan(t *testing.T, c *agentCLI) {
	t.Helper()
	c.blockPoll.Store(true)
	tool := []byte("#!/bin/sh\n[ -z \"$ARIS_AGENT_CHILD\" ] || exit 2\necho $$ > \"$HOME/child\"\nexec /bin/cat\n")
	if err := os.WriteFile(filepath.Join(c.home, "bin", "pi"), tool, 0o700); err != nil { //nolint:gosec // 受控的扫描进程。
		t.Fatal(err)
	}
	c.start(t)
	var pid int
	waitAgent(t, func() bool {
		raw, _ := os.ReadFile(filepath.Join(c.home, "child"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		return pid > 1 && c.polls.Load() > 0
	})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if err := c.command(ctx, "agent", "stop").Run(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || c.offline.Load() != 1 {
		t.Fatal("tool still alive or did not go offline")
	}
}

func agentLockSymlink(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(c.home, ".aris", "config.json")
	if err := os.Symlink(target, filepath.Join(c.dir, "daemon.lock")); err != nil {
		t.Fatal(err)
	}
	c.run(t, "start", false)
	if raw, err := os.ReadFile(target); err != nil || !strings.Contains(string(raw), daemonTestKey) || c.registered.Load() != 0 {
		t.Fatal("followed unsafe lock file")
	}
}
