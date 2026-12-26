package clientcmd_e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/bytedance/sonic"
)

// 在 macOS 仅替换服务管理器实现，执行真实 Linux helper；不连接宿主机的服务管理器。
func TestAgentSystemd(t *testing.T) { //nolint:paralleltest // 在构建阶段通过 t.Setenv 指定 Go overlay。
	root := projectRoot(t)
	if runtime.GOOS == "darwin" {
		dir := filepath.Join(root, "internal", "client", "agent")
		source, err := os.ReadFile(filepath.Join(dir, "service_linux.go"))
		if err != nil {
			t.Fatal(err)
		}
		tmp, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tmp.Close() }()
		source = bytes.Replace(source, []byte("//go:build linux"), []byte("//go:build darwin"), 1)
		if err := tmp.WriteFile("service.go", source, 0o600); err != nil {
			t.Fatal(err)
		}
		data, err := sonic.Marshal(map[string]map[string]string{
			"Replace": {filepath.Join(dir, "service_darwin.go"): filepath.Join(tmp.Name(), "service.go")},
		})
		if err != nil || tmp.WriteFile("overlay.json", data, 0o600) != nil {
			t.Fatal("无法构造 Linux 服务测试 overlay")
		}
		t.Setenv("GOFLAGS", os.Getenv("GOFLAGS")+" -overlay="+filepath.Join(tmp.Name(), "overlay.json"))
	}
	binary := buildClient(t, root, "-X main.version=v1.2.3")
	if runtime.GOOS == "darwin" {
		testSystemdLinks(t, binary)
	}
	for _, mode := range []string{"修复旧链接并在启动失败时降级", "保留同名普通文件", "重载超时", "启动已发出但超时"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c := newAgentCLI(t, binary)
			wants := filepath.Join(c.home, ".config", "systemd", "user", "default.target.wants")
			if err := os.MkdirAll(wants, 0o700); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(wants, "aris-agent.service")
			script := `#!/bin/sh
[ "$1" = --user ] || exit 2
if [ "$2" = daemon-reload ]; then exit 0; fi
exit 1
`
			switch mode {
			case "保留同名普通文件":
				if err := os.WriteFile(link, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "修复旧链接并在启动失败时降级":
				if err := os.Symlink("../obsolete.service", link); err != nil {
					t.Fatal(err)
				}
			default:
				if err := syscall.Mkfifo(filepath.Join(c.home, "gate"), 0o600); err != nil {
					t.Fatal(err)
				}
				script = "#!/bin/sh\n"
				if mode == "启动已发出但超时" {
					script += `[ "$2" = daemon-reload ] && exit 0
[ "$2" = start ] || exit 2
: > "$HOME/request"
`
				}
				script += `exec /bin/cat "$HOME/gate"`
			}
			if err := os.WriteFile(filepath.Join(c.home, "bin", "systemctl"), []byte(script), 0o700); err != nil { //nolint:gosec // 只执行临时 HOME 的调度器。
				t.Fatal(err)
			}
			c.registerGate <- struct{}{}
			if mode == "启动已发出但超时" {
				cmd := c.command(t.Context(), "agent", "start")
				var out bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &out
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				waitAgent(t, func() bool { _, err := os.Stat(filepath.Join(c.home, "request")); return err == nil })
				service := c.foregroundCommand(t.Context(), "agent", "start")
				if err := service.Start(); err != nil {
					t.Fatal(err)
				}
				if err := cmd.Wait(); err != nil || strings.Contains(out.String(), "警告") || c.registered.Load() != 1 {
					t.Errorf("已发出启动请求不应再降级：%v %s", err, out.String())
				}
				c.run(t, "stop", true)
				if err := service.Wait(); err != nil {
					t.Fatal(err)
				}
				return
			}
			out := c.run(t, "start", true)
			if mode == "保留同名普通文件" {
				if data, err := os.ReadFile(link); err != nil || string(data) != "keep" {
					t.Fatal("覆盖了用户文件")
				}
				assertAgentText(t, out, "无法安装", "已连接")
				return
			}
			if target, err := os.Readlink(link); err != nil || target != "../aris-agent.service" {
				t.Errorf("未修复 wants 链接：%q %v", target, err)
			}
			assertAgentText(t, out, "无法激活", "已连接")
		})
	}
}
