package clientcmd_e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

const (
	testAgentCommand  = "agent"
	testStartCommand  = "start"
	foregroundEnvFlag = "ARIS_AGENT_FOREGROUND=1"
)

func enableTestAutostart(t *testing.T, c *agentCLI) {
	t.Helper()
	// 用真正的显式启动生成授权，拒绝注册以便将运行交给前台监督者。
	c.reject.Store(true)
	c.run(t, "start", false)
	c.reject.Store(false)
	if c.registered.Swap(0) != 1 {
		t.Fatal("expected an initial registration")
	}
}

func (c *agentCLI) foregroundCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := c.command(ctx, args...)
	cmd.Env = append(cmd.Env, foregroundEnvFlag)
	return cmd
}

func autostartServiceFile(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", "top.lvlvko.aris.agent.plist")
	}
	return filepath.Join(home, ".config", "systemd", "user", "aris-agent.service")
}

func TestAgentAutostart(t *testing.T) {
	t.Parallel()
	binary := buildClient(t, projectRoot(t), "-X main.version=v1.2.3")

	t.Run("启动写入标记与服务单元，停止保留单元并清除标记", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		c.registerGate <- struct{}{}
		if out, err := c.command(t.Context(), "agent", "start").CombinedOutput(); err != nil {
			t.Fatalf("start: %v\n%s", err, out)
		}
		marker := filepath.Join(c.dir, "autostart")
		info, err := os.Lstat(marker)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			t.Fatalf("autostart marker missing or unsafe: info=%v err=%v", info, err)
		}
		if raw, err := os.ReadFile(marker); err != nil || len(raw) == 0 || strings.Contains(string(raw), daemonTestKey) || strings.Contains(string(raw), c.server.URL) {
			t.Fatal("missing or sensitive autostart authorization")
		}
		unit := autostartServiceFile(c.home)
		raw, err := os.ReadFile(unit)
		if err != nil {
			t.Fatalf("service unit missing: %v", err)
		}
		content := string(raw)
		pathKey := "PATH="
		foregroundKey := foregroundEnvFlag
		if runtime.GOOS == "darwin" {
			pathKey = "<key>PATH</key>"
			foregroundKey = "ARIS_AGENT_FOREGROUND"
		}
		for _, want := range []string{testAgentCommand, testStartCommand, pathKey, foregroundKey} {
			if !strings.Contains(content, want) {
				t.Fatalf("service unit missing %q: %s", want, content)
			}
		}
		if strings.Contains(content, daemonTestKey) {
			t.Fatal("service unit must not contain API key")
		}
		if runtime.GOOS == "darwin" {
			for _, want := range []string{"RunAtLoad", "SuccessfulExit", "ThrottleInterval"} {
				if !strings.Contains(content, want) {
					t.Fatalf("plist missing %q", want)
				}
			}
		} else {
			for _, want := range []string{"Restart=on-failure", "RestartSec=", "WantedBy=default.target"} {
				if !strings.Contains(content, want) {
					t.Fatalf("unit missing %q", want)
				}
			}
		}
		if out, err := c.command(t.Context(), "agent", "stop").CombinedOutput(); err != nil {
			t.Fatalf("stop: %v\n%s", err, out)
		}
		if _, err := os.Lstat(marker); !os.IsNotExist(err) {
			t.Fatalf("autostart marker should be removed: %v", err)
		}
		if _, err := os.Lstat(unit); err != nil {
			t.Fatalf("service unit should remain: %v", err)
		}
	})

	t.Run("配置与旧授权不匹配时拒绝监督者启动", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int32
		var observing atomic.Bool
		reject := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
		})
		c := newAgentWithTransport(t, binary, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if observing.Load() {
					reject(w, r)
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		other := httptest.NewServer(reject)
		defer other.Close()
		c.start(t)
		marker := filepath.Join(c.dir, "autostart")
		if err := syscall.Kill(c.read().PID, syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { return c.offline.Load() == 1 })
		observing.Store(true)
		check := func(name string) {
			t.Helper()
			if out, err := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand).CombinedOutput(); err != nil || requests.Swap(0) != 0 {
				t.Errorf("%s unexpectedly contacted control plane or failed: %v %s", name, err, out)
			}
		}
		c.save(t, other.URL, daemonTestKey)
		check("host")
		c.save(t, c.server.URL, "new-key")
		check("key")
		c.save(t, c.server.URL, daemonTestKey)
		root := filepath.Dir(c.dir)
		legacy := filepath.Join(root, "trace")
		if err := os.MkdirAll(legacy, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(root, "config.json"), filepath.Join(legacy, "config.json")); err != nil {
			t.Fatal(err)
		}
		check("source")
		c.save(t, c.server.URL, daemonTestKey)
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		check("legacy empty marker")
		observing.Store(false)
		c.start(t)
		c.run(t, "stop", true)
		observing.Store(true)
		check("stopped")
	})

	if runtime.GOOS == "linux" {
		testSystemdLinks(t, binary)
	}

	t.Run("无标记时前台 run 直接退出", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		out, err := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand).CombinedOutput()
		if err != nil {
			t.Fatalf("run without marker: %v\n%s", err, out)
		}
		if c.registered.Load() != 0 {
			t.Fatal("run without marker must not register")
		}
	})

	t.Run("前台运行 SIGTERM 优雅退出", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		enableTestAutostart(t, c)
		c.registerGate <- struct{}{}
		cmd := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { return c.registered.Load() > 0 && c.read().PID != 0 })
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("SIGTERM should exit 0: %v", err)
		}
		if c.offline.Load() == 0 {
			t.Fatal("expected offline report on graceful stop")
		}
	})

	t.Run("崩溃后监督者重启并重新注册", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		enableTestAutostart(t, c)
		c.registerGate <- struct{}{}
		cmd := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { return c.registered.Load() > 0 && c.read().PID != 0 })
		first := c.read().BootID
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		c.registerGate <- struct{}{}
		restarted := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand)
		if err := restarted.Start(); err != nil {
			t.Fatal(err)
		}
		waitAgent(t, func() bool { return c.registered.Load() >= 2 && c.read().BootID != first })
		if err := restarted.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := restarted.Wait(); err != nil {
			t.Fatalf("restarted daemon should exit 0 on SIGTERM: %v", err)
		}
	})

	t.Run("注册网络失败返回可重启退出码", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		enableTestAutostart(t, c)
		c.server.Close()
		out, err := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand).CombinedOutput()
		if err == nil {
			t.Fatalf("registration failure should exit non-zero: %s", out)
		}
		if strings.Contains(string(out), "aris agent logs") {
			t.Fatalf("foreground service printed the interactive startup panel: %s", out)
		}
	})

	t.Run("认证失败不触发重启", func(t *testing.T) {
		t.Parallel()
		c := newAgentCLI(t, binary)
		enableTestAutostart(t, c)
		c.reject.Store(true)
		out, err := c.foregroundCommand(t.Context(), testAgentCommand, testStartCommand).CombinedOutput()
		if err != nil {
			t.Fatalf("auth failure should exit 0 to avoid restart loop: %v\n%s", err, out)
		}
	})
}

func testSystemdLinks(t *testing.T, binary string) {
	t.Helper()
	for _, name := range []string{"relative", "absolute", "dangling", "file"} {
		t.Run("systemd-"+name, func(t *testing.T) {
			t.Parallel()
			checkSystemdLink(t, newAgentCLI(t, binary), name)
		})
	}
}

func checkSystemdLink(t *testing.T, c *agentCLI, name string) {
	t.Helper()
	unit := autostartServiceFile(c.home)
	wants := filepath.Join(filepath.Dir(unit), "default.target.wants")
	if err := os.MkdirAll(wants, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(wants, filepath.Base(unit))
	if name == "file" {
		if err := os.WriteFile(link, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		target := map[string]string{"relative": "../aris-agent.service", "absolute": unit, "dangling": "missing"}[name]
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		c.start(t)
		c.run(t, "stop", true)
		if name == "file" {
			if raw, err := os.ReadFile(link); err != nil || string(raw) != "keep" {
				t.Fatal("overwrote regular file")
			}
		} else if got, err := filepath.EvalSymlinks(link); err != nil || got != unit {
			t.Fatalf("broken wants link: %s %v", got, err)
		}
	}
}
