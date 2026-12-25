package clientcmd_e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/config"
)

func modelExportFixture(t *testing.T) (python, binary, host string) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 required for PTY test")
	}
	binary = buildClient(t, projectRoot(t), "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/cli/v1/model/list" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, "fixtures/export_models.json")
	}))
	t.Cleanup(server.Close)
	return python, binary, server.URL
}

func modelExportEnv(home, lang string) []string {
	return []string{
		"HOME=" + home, "PATH=" + os.Getenv("PATH"),
		"MINIMAX_DATA_DIR=" + filepath.Join(home, "profile"), "MAVIS_DATA_DIR=" + filepath.Join(home, "legacy"),
		"ARIS_LANG=" + lang, "LANG=en_US.UTF-8", "ARIS_NO_UPDATE_CHECK=1", "TERM=screen-256color", "NO_COLOR=1",
	}
}

func TestInteractiveModelExport(t *testing.T) {
	t.Parallel()
	python, binary, host := modelExportFixture(t)
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "fixtures/export_pty.py", binary, host)
	cmd.Env = modelExportEnv(home, "en")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PTY export: %v\n%s", err, out)
	}
}

func TestModelExportLocale(t *testing.T) {
	t.Parallel()
	python, binary, host := modelExportFixture(t)
	// 等待不受语言影响的页面标记再发送按键，不靠延时同步。
	const driver = `
import os, pty, sys
steps = [(b'vendor-first', b' \r'), (b'OpenCode', b'\x1b[B\r'),
         (b'POST /api/openai/v1/responses', b'\x1b[B\r'), (b'[y/N]', sys.argv[2].encode())]
pending = bytearray()
def reply(fd):
    data = os.read(fd, 8192)
    pending.extend(data)
    if steps and steps[0][0] in pending:
        os.write(fd, steps.pop(0)[1])
        pending.clear()
    return data
status = pty.spawn([sys.argv[1], 'model', 'export'], reply)
sys.exit(os.WEXITSTATUS(status) if os.WIFEXITED(status) else 2)
`
	for _, tc := range []struct {
		lang, canceled, done, configLabel, backup string
		prompts                                   []string
	}{
		{
			lang: "en", canceled: "export canceled; no files written", done: "Pi configured with 1 model",
			configLabel: "Config: ", backup: "Backup: ",
			prompts: []string{"Filter models", "Choose a harness", "Choose an API protocol", "[Current]", "Apply changes?"},
		},
		{
			lang: "zh", canceled: "已取消导出，未写入任何文件", done: "已为 Pi 配置 1 个模型",
			configLabel: "配置文件：", backup: "备份：",
			prompts: []string{"筛选模型", "选择客户端", "选择 API 协议", "[当前]", "确认应用更改？"},
		},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			store := config.NewStore(config.Paths{Root: filepath.Join(home, ".aris")})
			const key = "private-fixture"
			if err := store.Save(t.Context(), config.Config{Host: host, APIKey: key}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, ".pi", "agent", "models.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			const original = `{"providers":{"aris-mass":{"api":"openai-responses","models":[{"id":"local-only"}]}}}`
			if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			run := func(input string, exitCode int, want ...string) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, python, "-c", driver, binary, input)
				cmd.Env = modelExportEnv(home, tc.lang)
				out, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exitCode {
					t.Fatalf("export: unexpected process result: %v", err)
				}
				if strings.Contains(string(out), key) {
					t.Fatal("credential in terminal output")
				}
				if tc.lang == "zh" {
					for _, text := range []string{
						"Filter models", "Choose a harness", "Current", "Apply changes?", "export canceled",
						"Backup:", "Protocol:", "Config:", "Provider:", "Base URL:",
					} {
						if strings.Contains(string(out), text) {
							t.Errorf("unexpected English text %q", text)
						}
					}
				}
				want = append(want, tc.prompts...)
				for _, text := range append(want, "local-only", "Anthropic Messages", "aris-mass") {
					if !strings.Contains(string(out), text) {
						t.Errorf("missing %q in export output", text)
					}
				}
			}
			run("\x03", 1, tc.canceled)
			if data, err := os.ReadFile(path); err != nil || string(data) != original {
				t.Fatal("cancellation modified config")
			}
			if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
				t.Fatal("cancellation created a backup")
			}
			run("Y", 0, tc.done, host+"/api/anthropic", tc.configLabel+path+" ", tc.backup+path+".bak ")
			if backup, err := os.ReadFile(path + ".bak"); err != nil || string(backup) != original {
				t.Fatal("missing original backup")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			protocol, err := sonic.Get(data, "providers", "aris-mass", "api")
			if err != nil {
				t.Fatal("missing exported protocol")
			}
			if value, err := protocol.String(); err != nil || value != "anthropic-messages" {
				t.Fatal("wrong exported protocol")
			}
		})
	}
}
