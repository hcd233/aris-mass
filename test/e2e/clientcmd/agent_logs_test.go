package clientcmd_e2e

import (
	"bufio"
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestAgentLogsCommand(t *testing.T) {
	t.Parallel()
	binary := buildClient(t, projectRoot(t), "-X main.version=v1.2.3")
	run := func(t *testing.T, home, lang string, code int, flags ...string) (string, string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, append([]string{"agent", "logs"}, flags...)...)
		cmd.Env = []string{"HOME=" + home, "ARIS_LANG=" + lang, "CLICOLOR_FORCE=1", "TERM=screen-256color"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || (code != 0 && len(out) != 0) {
			t.Fatalf("%v: %v stdout=%q stderr=%q", flags, err, out, stderr.String())
		}
		text := string(out) + stderr.String()
		if strings.Contains(text, "private-") || strings.Contains(text, "\x1b") || strings.Contains(text, home) {
			t.Fatalf("unsafe output: %q", text)
		}
		return string(out), stderr.String()
	}
	t.Run("只回放合法的失败请求编号", func(t *testing.T) {
		t.Parallel()
		const id = "11111111-1111-4111-8111-111111111111"
		home, path := agentLogHome(t)
		line := strings.Replace(warningLine, `}`, `,"traceID":"`+id+`"}`, 1)
		writeAgentLog(t, path, startLine+line+strings.Replace(line, id, "private-bad", 1))
		for _, lang := range []string{"zh", "en"} {
			text, diag := run(t, home, lang, 0, "--level", "warn")
			assertAgentText(t, text, "disconnected", `"traceID": "`+id+`"`)
			out, warning := run(t, home, lang, 0, "--json")
			if out != startLine+line || warning == "" || diag == "" {
				t.Fatal("unexpected log projection or missing damage diagnostic")
			}
		}
	})
	t.Run("离线且不创建配置", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		out, diagnostic := run(t, home, "zh", 0)
		assertAgentText(t, out, "暂无", "日志")
		if diagnostic != "" {
			t.Fatal(diagnostic)
		}
		out, diagnostic = run(t, home, "en", 0, "--json")
		if out != "" || diagnostic != "" {
			t.Fatalf("empty JSON: %q %q", out, diagnostic)
		}
		if _, err := os.Stat(filepath.Join(home, ".aris")); !os.IsNotExist(err) {
			t.Fatalf("log reader created a directory: %v", err)
		}
	})
	t.Run("跨文件先过滤再截尾", func(t *testing.T) {
		t.Parallel()
		home, path := agentLogHome(t)
		writeAgentLog(t, path+".1", failureLine+warningLine+strings.Repeat(startLine, 48))
		writeAgentLog(t, path, failureLine+startLine)
		out, diagnostic := run(t, home, "zh", 0, "--json")
		if out != strings.Repeat(startLine, 48)+failureLine+startLine || diagnostic != "" {
			t.Fatalf("default 50: %q %q", out, diagnostic)
		}
		for _, lang := range []string{"en", "zh"} {
			for _, tc := range []struct{ flags, want string }{
				{"--level warn -n 2", warningLine + failureLine},
				{"--tail 10000 --level error", failureLine + failureLine},
				{"-n0", ""},
				{"--tail=01 --level info", startLine},
				{"-n 08", strings.Repeat(startLine, 6) + failureLine + startLine},
			} {
				out, diagnostic := run(t, home, lang, 0, append(strings.Fields(tc.flags), "--json")...)
				if out != tc.want || diagnostic != "" {
					t.Fatalf("%s %s: stdout=%q stderr=%q", lang, tc.flags, out, diagnostic)
				}
			}
		}
		out, diagnostic = run(t, home, "zh", 0, "--level=warn", "--tail", "2")
		assertAgentText(t, out, "\tWARN\tagent\tdisconnected\t", `"reason": "network"`, "\tERROR\tagent\ttask_failed\t", `"tool": "pi"`, `"reason": "busy"`)
		if strings.Count(out, "\n") != 2 || diagnostic != "" {
			t.Fatalf("text: %q %q", out, diagnostic)
		}
		english, diagnostic := run(t, home, "en", 0, "-n", "2", "--level=warn")
		if english != out || diagnostic != "" {
			t.Fatalf("log output depends on locale: %q %q", english, diagnostic)
		}
	})
	t.Run("拒绝非法参数且不回显", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		for _, flags := range []string{
			"-n -1", "--tail=10001", "--tail=", "--tail=0x2", "--tail private-number", "--level=", "--level DEBUG",
			"--level private-level", "--private-flag", "private-argument", "--json=private-value", "-f=private-value",
		} {
			_, diagnostic := run(t, home, "zh", 1, strings.Fields(flags)...)
			if !strings.Contains(diagnostic, "--") || strings.Contains(diagnostic, "validation:") {
				t.Errorf("%s: %q", flags, diagnostic)
			}
		}
	})
	t.Run("机器模式缺值诊断", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		_, want := run(t, home, "en", 1, "--json", "--tail=")
		assertAgentText(t, want, "--tail", "10000")
		for _, lang := range []string{"en", "zh"} {
			for _, flag := range []string{"--tail", "--tail=", "-n", "--level"} {
				if _, got := run(t, home, lang, 1, "--json", flag); got != want {
					t.Errorf("%s %s: %q, want %q", lang, flag, got, want)
				}
			}
		}
	})
	t.Run("结构化任务日志只接受安全字段", func(t *testing.T) {
		t.Parallel()
		home, path := agentLogHome(t)
		line := strings.Replace(failureLine, `}`, `,"action":"rename","durationNs":125000000}`, 1)
		badAction := strings.Replace(line, "rename", "private-prompt", 1)
		badDuration := strings.Replace(line, "125000000", "-1", 1)
		badStart := strings.Replace(startLine, `}`, `,"action":"send"}`, 1)
		writeAgentLog(t, path, line+badAction+badDuration+badStart)
		out, diagnostic := run(t, home, "zh", 0)
		assertAgentText(t, out, `"action": "rename"`, `"duration": "125ms"`)
		if strings.Count(out, "\n") != 1 || diagnostic == "" {
			t.Fatalf("invalid task fields: %q %q", out, diagnostic)
		}
		out, _ = run(t, home, "en", 0, "--json")
		if out != line {
			t.Fatalf("task JSONL: %q", out)
		}
	})
	t.Run("白名单重编码与半行", func(t *testing.T) {
		t.Parallel()
		home, path := agentLogHome(t)
		first := strings.Replace(startLine, `"info"`, `"\u0069nfo"`, 1)
		bad := strings.Replace(startLine, `}`, `,"message":"private-body"}`, 1)
		writeAgentLog(t, path, first+bad+"private-broken\x1b[2J\n"+strings.TrimSuffix(failureLine, "\n"))
		var previous string
		for _, lang := range []string{"zh", "en"} {
			out, diagnostic := run(t, home, lang, 0, "--json")
			if out != startLine || diagnostic == "" || (previous != "" && diagnostic != previous) {
				t.Fatalf("unsafe or unstable JSON: %q %q", out, diagnostic)
			}
			previous = diagnostic
		}
		out, diagnostic := run(t, home, "zh", 0)
		assertAgentText(t, out, "\tINFO\tagent\tstarted")
		assertAgentText(t, diagnostic, "跳过", "日志")
	})
	t.Run("拒绝权限异常和符号链接", func(t *testing.T) {
		t.Parallel()
		home, path := agentLogHome(t)
		writeAgentLog(t, path, startLine)
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
		_, diagnostic := run(t, home, "zh", 1)
		assertAgentText(t, diagnostic, "权限")
		target := filepath.Join(home, "private-target")
		if err := os.Rename(path, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(target, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		_, diagnostic = run(t, home, "en", 1, "--json")
		assertAgentText(t, diagnostic, "permissions")
		_, zh := run(t, home, "zh", 1, "--json")
		if zh != diagnostic {
			t.Fatalf("locale-dependent JSON error: %q %q", diagnostic, zh)
		}
	})
	t.Run("跟随轮转后取消", func(t *testing.T) {
		t.Parallel()
		followAgentLogs(t, binary)
	})
	for _, mode := range []string{"text", "json"} {
		t.Run("背压中断/"+mode, func(t *testing.T) {
			t.Parallel()
			interruptBlockedLogs(t, binary, mode)
		})
	}
	t.Run("只跟随新记录", func(t *testing.T) {
		t.Parallel()
		followNewLogs(t, binary)
	})
	t.Run("终端离线", func(t *testing.T) {
		t.Parallel()
		agentLogsTerminal(t, binary)
	})
}

const (
	startLine   = `{"time":"2026-12-25T01:02:03Z","level":"info","event":"started"}` + "\n"
	warningLine = `{"time":"2026-12-25T01:02:04Z","level":"warn","event":"disconnected","reason":"network"}` + "\n"
	failureLine = `{"time":"2026-12-25T01:02:05Z","level":"error","event":"task_failed","reason":"busy","tool":"pi"}` + "\n"
)

func writeAgentLog(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func agentLogHome(t *testing.T) (home, path string) {
	t.Helper()
	home = t.TempDir()
	path = filepath.Join(home, ".aris", "agent", "agent.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeAgentLog(t, filepath.Join(home, ".aris", "config.json"), "private-broken-config")
	return home, path
}

func followAgentLogs(t *testing.T, binary string) {
	t.Helper()
	home, path := agentLogHome(t)
	writeAgentLog(t, path, startLine+warningLine)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "agent", "logs", "--follow", "--json", "-n", "1", "--level", "warn")
	cmd.Env = []string{"HOME=" + home, "ARIS_LANG=zh"}
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(pipe)
	read := func(want string) {
		t.Helper()
		got, err := reader.ReadString('\n')
		if err != nil || got != want {
			t.Fatalf("read %q want %q: %v", got, want, err)
		}
	}
	read(warningLine)
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	writeAgentLog(t, path, startLine+failureLine)
	read(failureLine)
	writeAgentLog(t, path, warningLine) // 同 inode 截断。
	read(warningLine)
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil || diagnostic.Len() != 0 {
		t.Fatalf("interrupt: %v %q", err, diagnostic.String())
	}
}

func interruptBlockedLogs(t *testing.T, binary, mode string) {
	t.Helper()
	home, path := agentLogHome(t)
	writeAgentLog(t, path, strings.Repeat(failureLine, 10000))
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close() // 一直保留读端但不消费，避免 SIGPIPE 代替 SIGINT 结束进程。
	defer writer.Close()
	fd := writer.Fd()
	if fd > math.MaxInt32 {
		t.Errorf("invalid pipe fd: %d", fd)
		return
	}
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
	flags := func() int {
		t.Helper()
		value, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	// Darwin 首次写入后 F_GETFL 还会带上内核状态位，先写一个字节再取基准。
	if _, err := writer.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	original := flags()
	args := []string{"agent", "logs", "--follow", "--tail=10000"}
	if mode == "json" {
		args = append(args, "--json")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"HOME=" + home, "ARIS_LANG=zh"}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = writer, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	waitAgent(t, func() bool {
		n, err := unix.Poll(poll, 0)
		return err == nil && n == 0
	})
	if got := flags(); got != original {
		t.Errorf("follow changed shared pipe flags from %#x to %#x", original, got)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	deadline := time.AfterFunc(2*time.Second, cancel)
	defer deadline.Stop()
	if err := cmd.Wait(); err != nil || stderr.Len() != 0 {
		t.Fatalf("SIGINT under pipe backpressure: %v, stderr=%q", err, stderr.String())
	}
	if got := flags(); got != original {
		t.Errorf("follow left shared pipe flags at %#x, want %#x", got, original)
	}
}

func followNewLogs(t *testing.T, binary string) {
	t.Helper()
	home, path := agentLogHome(t)
	writeAgentLog(t, path, warningLine)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var diagnostic bytes.Buffer
	// 零回放没有就绪输出；持续追加不同事件，直到看到首条新记录再取消。
	out, err := os.CreateTemp(home, "follow")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	appendTo, err := dir.OpenFile(filepath.Base(path), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer appendTo.Close()
	live := exec.CommandContext(ctx, binary, "agent", "logs", "-f", "--tail=0", "--json")
	live.Env = []string{"HOME=" + home, "ARIS_LANG=en"}
	live.Stdout, live.Stderr = out, &diagnostic
	if err := live.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool {
		if _, err := appendTo.WriteString(startLine); err != nil {
			t.Fatal(err)
		}
		info, err := out.Stat()
		return err == nil && info.Size() > 0
	})
	if err := live.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := live.Wait(); err != nil || diagnostic.Len() != 0 {
		t.Fatalf("interrupt with tail zero: %v %q", err, diagnostic.String())
	}
	data, err := os.ReadFile(out.Name())
	if err != nil || len(data) == 0 || strings.ReplaceAll(string(data), startLine, "") != "" {
		t.Fatalf("expected new entries only: %q %v", data, err)
	}
}

func agentLogsTerminal(t *testing.T, binary string) {
	t.Helper()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script unavailable")
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	home := t.TempDir()
	dir := filepath.Join(home, ".aris", "agent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeAgentLog(t, filepath.Join(dir, "agent.log"), warningLine)
	const action = `stty cols 36 rows 24; exec "$ARIS_TEST_CLIENT" agent "$ARIS_TEST_ACTION" ${ARIS_TEST_JSON:+--json}`
	args := []string{"-q", os.DevNull, "/bin/sh", "-c", action}
	if runtime.GOOS == "linux" {
		args = []string{"-qec", action, os.DevNull}
	}
	run := func(name string, extra ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, script, args...)
		cmd.Env = append([]string{
			"SHELL=/bin/sh", "HOME=" + home, "TERM=screen-256color", "ARIS_LANG=zh",
			"ARIS_TEST_CLIENT=" + binary, "ARIS_TEST_ACTION=" + name, "ARIS_UPDATE_BASE_URL=" + server.URL,
		}, extra...)
		// 保持输入端打开，否则 macOS script 会把 stdin 的 EOF 回显到伪终端。
		if _, err := cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		return strings.ReplaceAll(string(out), "\r\n", "\n")
	}
	assertAgentText(t, run("status"), "已停止")
	if requests.Swap(0) == 0 {
		t.Fatal("control command did not reach the test update source")
	}
	assertAgentText(t, run("logs"), "WARN", "\x1b[")
	plain := run("logs", "NO_COLOR=", "CLICOLOR_FORCE=1")
	assertAgentText(t, plain, "WARN", "disconnected")
	if strings.Contains(plain, "\x1b") {
		t.Fatalf("NO_COLOR ignored: %q", plain)
	}
	if got := run("logs", "ARIS_TEST_JSON=1"); got != warningLine {
		t.Fatalf("JSON in a terminal: %q", got)
	}
	if requests.Load() != 0 {
		t.Fatalf("log command probed update source %d times", requests.Load())
	}
}
