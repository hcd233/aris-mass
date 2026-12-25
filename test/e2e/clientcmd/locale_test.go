package clientcmd_e2e

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/config"
)

func TestInteractiveErrors(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 required for PTY test")
	}
	binary := buildClient(t, projectRoot(t), "")
	// 表单用伪终端交互，stderr 单独传回，不能让已翻译的进度行掩盖最终诊断。
	const driver = `
import errno, fcntl, os, pty, select, struct, subprocess, sys, termios, time
mode, prompt, notice = sys.argv[1:4]
steps = []
if mode == 'empty':
    steps = [(prompt.encode(), b'\r'), (notice.encode(), b'\x03')]
elif mode != 'model':
    steps = [(prompt.encode(), b'\x1b[C\r')]
master, slave = pty.openpty()
fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack('HHHH', 32, 160, 0, 0))
proc = subprocess.Popen(sys.argv[4:], stdin=slave, stdout=slave)
os.close(slave)
pending = bytearray()
deadline = time.monotonic() + 6
try:
    while True:
        wait = deadline - time.monotonic()
        if wait <= 0 or not select.select([master], [], [], wait)[0]:
            sys.exit(3)
        try:
            data = os.read(master, 8192)
        except OSError as exc:
            if exc.errno != errno.EIO:
                raise
            break
        if not data:
            break
        sys.stdout.buffer.write(data)
        pending.extend(data)
        if steps and steps[0][0] in pending:
            os.write(master, steps.pop(0)[1])
            pending.clear()
    sys.exit(proc.wait(timeout=1) if not steps else 2)
finally:
    if proc.poll() is None:
        proc.kill()
        proc.wait()
    os.close(master)
`
	for _, tc := range []struct{ lang, mode, prompt, notice, diagnostic string }{
		{"zh", "health", "连接失败。是否重试？", "健康检查", "健康检查请求被拒绝，HTTP 状态码 503"},
		{"en", "health", "Connection failed. Retry?", "health check", "health check rejected with status 503"},
		{"zh", "key", "是否重新校验 API 密钥？", "API 密钥校验失败", "API 密钥校验请求被拒绝，HTTP 状态码 401"},
		{"en", "key", "Retry API key?", "API key validation failed", "API key check rejected with status 401"},
		{"zh", "model", "", "", "获取模型列表请求被拒绝，HTTP 状态码 401"},
		{"en", "model", "", "", "list models rejected with status 401"},
		{"zh", "empty", "┃ >", "请输入 API 密钥", "已取消初始化"},
		{"en", "empty", "┃ >", "api key is required", "setup canceled"},
	} {
		t.Run(tc.lang+"/"+tc.mode, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.mode == "health" {
					http.Error(w, "private-response", http.StatusServiceUnavailable)
				} else if strings.HasSuffix(r.URL.Path, "/health") {
					w.WriteHeader(http.StatusOK)
				} else {
					http.Error(w, "private-response", http.StatusUnauthorized)
				}
			}))
			defer server.Close()
			home := t.TempDir()
			host := server.URL + "/private-path"
			env := modelExportEnv(home, tc.lang)
			args := []string{"-c", driver, tc.mode, tc.prompt, tc.notice, binary}
			if tc.mode == "model" {
				store := config.NewStore(config.Paths{Root: filepath.Join(home, ".aris")})
				if err := store.Save(t.Context(), config.Config{Host: host, APIKey: "private-key"}); err != nil {
					t.Fatal(err)
				}
				args = append(args, "model", "export")
			} else {
				args = append(args, "init", "--host", host)
				if tc.mode != "empty" {
					env = append(env, "ARIS_API_KEY=private-key")
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, python, args...)
			cmd.Env = env
			cmd.WaitDelay = time.Second
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			text := string(out) + stderr.String()
			if strings.Contains(text, "private-") {
				t.Fatal("credential, URL path or upstream content in diagnostics")
			}
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || stderr.String() != tc.diagnostic+"\n" {
				t.Errorf("expected localized exit 1: %v stderr=%q", err, stderr.String())
			}
			if !strings.Contains(string(out), tc.notice) || strings.Contains(text, "validation:") {
				t.Errorf("bad prompt: %q", out)
			}
		})
	}
}

func TestCLILocale(t *testing.T) {
	t.Parallel()
	binary := buildClient(t, projectRoot(t), "-X main.version=v1.2.3")
	home := t.TempDir()
	source := url.URL{
		Scheme: "http", Host: "mirror.example.invalid", User: url.UserPassword("test", "private"),
		Path: "/private", RawQuery: "token=private",
	}
	updateURL := source.String()
	run := func(t *testing.T, lang string, fail bool, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // init 不能打开父进程的 /dev/tty。
		cmd.Env = []string{
			"HOME=" + home, "ARIS_LANG=" + lang, "LANG=en_US.UTF-8", "NO_COLOR=1", "CLICOLOR_FORCE=1",
			"ARIS_NO_UPDATE_CHECK=1", "ARIS_UPDATE_BASE_URL=" + updateURL,
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if (err != nil) != fail || (fail && stdout.Len() != 0) || (!fail && stderr.Len() != 0) {
			t.Fatalf("%s %v: %v, stdout=%q stderr=%q", lang, args, err, stdout.String(), stderr.String())
		}
		out := stdout.String() + stderr.String()
		if strings.Contains(out, "private") || strings.Contains(out, "\x1b") {
			t.Fatalf("unsafe output: %q", out)
		}
		if fail && (strings.HasPrefix(out, "validation:") || strings.HasPrefix(out, "internal_error:")) {
			t.Fatalf("internal category leaked: %q", out)
		}
		return out
	}
	t.Run("commands", func(t *testing.T) {
		for _, tc := range []struct {
			lang string
			args string
			fail bool
			want []string
		}{
			{"zh", "--help", false, []string{"Aris 客户端", "用法", "可用命令", "选项", "显示帮助", "补全", "--version"}},
			{"en", "--help", false, []string{"Aris client", "Usage:", "Available Commands:", "Flags:", "--version"}},
			{"en", "--help", false, []string{"Manage the local Agent"}},
			{"en", "agent --help", false, []string{"Start", "Stop", "status", "logs", "local"}},
			{"zh", "agent logs --help", false, []string{"日志", "--level", "--tail", "-n", "50", "10000", "--follow", "-f", "--json"}},
			{"en", "agent logs --help", false, []string{"logs", "--tail", "--level", "--json", "--follow"}},
			{"zh", "agent start", true, []string{"请先", "aris init"}},
			{"zh", "agent status --private", true, []string{"选项", "aris agent status"}},
			{"zh", "help init", false, []string{"初始化", "--host", "服务器地址"}},
			{"zh", "init --host=https://demo.invalid/x?token=private --help", false, []string{"初始化", "--host"}},
			{"zh", "help --help", false, []string{"查看", "帮助"}},
			{"zh", "completion bash --help", false, []string{
				"补全", "--no-descriptions", "禁用", "bash-completion", "source <(aris completion bash)",
				"/etc/bash_completion.d/aris", "$(brew --prefix)",
			}},
			{"zh", "help completion zsh", false, []string{
				"compinit", "source <(aris completion zsh)", "${fpath[1]}/_aris", "share/zsh/site-functions/_aris",
			}},
			{"zh", "help completion fish", false, []string{
				"当前会话", "aris completion fish | source", "aris completion fish > ~/.config/fish/completions/aris.fish",
			}},
			{"en", "help completion fish", false, []string{"current shell session", "aris completion fish | source"}},
			{"zh", "help completion powershell", false, []string{
				"当前会话", "aris completion powershell | Out-String | Invoke-Expression", "$PROFILE",
			}},
			{"zh", "model export --help", false, []string{"导出", "minimax-code"}},
			{"zh", "status --help", false, []string{"状态", "--json", "机器"}},
			{"zh", "status", false, []string{"服务器", "未初始化", "aris init", "aris model export"}},
			{"en", "status", false, []string{"Server", "not initialized", "aris init"}},
			{"zh", "private", true, []string{"未知命令", "--help"}},
			{"zh", "help private", true, []string{"未知命令"}},
			{"zh", "model private", true, []string{"未知命令", "aris model"}},
			{"zh", "model private --help", true, []string{"未知命令", "aris model"}},
			{"en", "agent private -h", true, []string{"Unknown command", "aris agent"}},
			{"en", "--version private", true, []string{"Unknown command", "aris --help"}},
			{"zh", "version private", true, []string{"参数", "aris version"}},
			{"zh", "status --json=private", true, []string{"选项", "--help"}},
			{"zh", "status --json --private", true, []string{"选项", "--help"}},
			{"zh", "status --json private", true, []string{"参数", "--help"}},
			{"en", "status --private", true, []string{"flag", "--help"}},
			{"zh", "init --host", true, []string{"选项"}},
			{"zh", "init", true, []string{"aris init", "交互式终端"}},
			{"zh", "update", true, []string{"不安全", "更新源"}},
			{"en", "update", true, []string{"Refusing insecure update source"}},
		} {
			t.Run(tc.lang+"/"+tc.args, func(t *testing.T) {
				t.Parallel()
				out := run(t, tc.lang, tc.fail, strings.Fields(tc.args)...)
				for _, want := range tc.want {
					if !strings.Contains(out, want) {
						t.Errorf("output %q missing %q", out, want)
					}
				}
				if tc.lang == "zh" && strings.Contains(out, "Usage:") {
					t.Error("default usage leaked into localized help")
				}
			})
		}
	})
	t.Run("completion protocol", func(t *testing.T) {
		for _, name := range []string{"__complete", "__completeNoDesc"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				debug := filepath.Join(t.TempDir(), "completion.log")
				for _, tc := range []struct {
					args      []string
					directive string
				}{
					{[]string{"--host=https://demo.invalid/x?token=demo-marker", "--invalid", ""}, ":0\n"},
					{[]string{"--demo-marker=value"}, ":0\n"},
					{[]string{"--h"}, ":4\n"},
				} {
					cmd := exec.CommandContext(t.Context(), binary, append([]string{name, "init"}, tc.args...)...)
					cmd.Env = []string{"HOME=" + home, "ARIS_LANG=zh", "ARIS_NO_UPDATE_CHECK=1", "BASH_COMP_DEBUG_FILE=" + debug}
					var stderr bytes.Buffer
					cmd.Stderr = &stderr
					out, err := cmd.Output()
					if err != nil || !strings.HasSuffix(string(out), tc.directive) {
						t.Fatalf("completion: %v stdout=%q", err, out)
					}
					if tc.directive == ":4\n" {
						hasDescription := bytes.Contains(out, []byte("--host\t"))
						if !bytes.Contains(out, []byte("--host")) || hasDescription != (name == "__complete") {
							t.Fatalf("lost completion candidates or descriptions: %q", out)
						}
					}
					log, readErr := os.ReadFile(debug)
					if readErr != nil && !os.IsNotExist(readErr) {
						t.Fatal(readErr)
					}
					for _, text := range []string{string(out), stderr.String(), string(log)} {
						if strings.Contains(text, "demo-marker") || strings.Contains(text, "demo.invalid") {
							t.Errorf("completion exposed input: %q", text)
						}
					}
				}
			})
		}
	})
	t.Run("read-only stdout", func(t *testing.T) {
		t.Parallel()
		readonly, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer readonly.Close()
		for _, lang := range []string{"zh", "en"} {
			cmd := exec.CommandContext(t.Context(), binary, "status", "--json")
			cmd.Env = []string{"HOME=" + t.TempDir(), "ARIS_LANG=" + lang, "ARIS_NO_UPDATE_CHECK=1"}
			var stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = readonly, &stderr
			if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
				t.Fatalf("%s: expected exit 1 on read-only stdout, got %v", lang, err)
			}
			if got := stderr.String(); got != "write /dev/stdout: bad file descriptor\n" {
				t.Errorf("%s: changed machine write diagnostic: %q", lang, got)
			}
		}
	})
	t.Run("missing home", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{{"status"}, {"agent", "status"}} {
			cmd := exec.CommandContext(t.Context(), binary, args...)
			cmd.Env = []string{"HOME=", "ARIS_LANG=zh", "ARIS_NO_UPDATE_CHECK=1"}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err == nil || len(out) != 0 || !strings.HasPrefix(stderr.String(), "无法") || strings.Contains(stderr.String(), "HOME") {
				t.Fatalf("human HOME failure: %v stdout=%q stderr=%q", err, out, stderr.String())
			}
		}
		var diagnostic string
		for _, lang := range []string{"en", "zh"} {
			cmd := exec.CommandContext(t.Context(), binary, "status", "--json")
			cmd.Env = []string{"HOME=", "ARIS_LANG=" + lang, "ARIS_NO_UPDATE_CHECK=1"}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || len(out) != 0 || !strings.Contains(stderr.String(), "HOME") {
				t.Fatalf("missing HOME: %v stdout=%q stderr=%q", err, out, stderr.String())
			}
			if diagnostic != "" && diagnostic != stderr.String() {
				t.Errorf("machine error depends on locale: %q vs %q", diagnostic, stderr.String())
			}
			if stderr.String() != "internal_error: cannot resolve configuration directory: HOME is not set\n" {
				t.Fatalf("changed machine diagnostic: %q", stderr.String())
			}
			diagnostic = stderr.String()
		}
	})
	for _, lang := range []string{"zh", "en"} {
		for _, arg := range []string{"version", "--version", "-v"} {
			if out := run(t, lang, false, arg); out != "v1.2.3\n" {
				t.Fatalf("%s %s: %q", lang, arg, out)
			}
		}
	}
	updateURL = newReleaseServer(t, "v1.2.3", nil, "").URL
	if out := run(t, "zh", false, "update"); !strings.Contains(out, "已是最新版本") || !strings.Contains(out, "v1.2.3") {
		t.Errorf("localized update: %s", out)
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://mirror.example.invalid/private?secret=private", http.StatusFound)
	}))
	t.Cleanup(redirect.Close)
	updateURL = redirect.URL
	if out := run(t, "zh", true, "update"); !strings.Contains(out, "不安全") {
		t.Errorf("localized redirect rejection: %s", out)
	}
	machine := func() string {
		t.Helper()
		en := run(t, "en", false, "status", "--json")
		zh := run(t, "zh", false, "status", "--json")
		if !sonic.Valid([]byte(en)) || zh != en {
			t.Fatalf("invalid or locale-dependent JSON: en=%q zh=%q", en, zh)
		}
		return en
	}
	if out := machine(); !strings.Contains(out, `"configFound": false`) {
		t.Fatalf("empty status: %s", out)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "private upstream text", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	store := config.NewStore(config.Paths{Root: filepath.Join(home, ".aris")})
	if err := store.Save(t.Context(), config.Config{Host: server.URL, APIKey: "private-key"}); err != nil {
		t.Fatal(err)
	}
	if out := machine(); !strings.Contains(out, "health check rejected with status 401") || !strings.Contains(out, "API key check rejected with status 401") {
		t.Fatalf("machine diagnostics: %s", out)
	}
	if out := run(t, "zh", false, "status"); !strings.Contains(out, "401") || strings.Contains(out, "rejected") || !strings.Contains(out, "无效") {
		t.Fatalf("human diagnostics: %s", out)
	}
	base := server.URL + "/tenant/a%2Fb/"
	withSecrets, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	withSecrets.User = url.UserPassword("private-user", "private-password")
	withSecrets.RawQuery = "token=private-query"
	withSecrets.Fragment = "private-fragment"
	for _, host := range []string{base, withSecrets.String()} {
		if err := store.Save(t.Context(), config.Config{Host: host, APIKey: "private-key"}); err != nil {
			t.Fatal(err)
		}
		var report struct {
			Host string `json:"host"`
		}
		if err := sonic.UnmarshalString(machine(), &report); err != nil || report.Host != base {
			t.Fatalf("machine status host = %q, want %q (err=%v)", report.Host, base, err)
		}
	}
}
