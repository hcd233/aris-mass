package clientcmd_e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "autostart"), nil, 0o600); err != nil {
		t.Fatal(err)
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
