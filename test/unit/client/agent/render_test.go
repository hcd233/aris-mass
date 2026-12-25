package agent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/i18n"
)

func TestAgentRender(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "1")
	text := i18n.Text
	check := func(out string, values ...string) {
		t.Helper()
		if strings.ContainsAny(out, "\x1b\r\t\u2028\u202e\u0085") || strings.Contains(out, "private-") || strings.Contains(out, "%!") {
			t.Fatalf("unsafe text: %q", out)
		}
		for _, value := range values {
			if !strings.Contains(out, value) {
				t.Errorf("missing %q in %q", value, out)
			}
		}
	}
	r := agent.Renderer{Width: 90, Color: true}
	state := agent.Status{BootID: "private-boot"}
	check(r.Status(agent.Status{}), text("Stopped", "已停止"), "aris agent logs", "aris agent start")
	check(r.Status(state), text("Registering", "正在注册"), "aris agent logs")
	check(r.Stop(true), text("Stopped", "已停止"), "aris agent start")
	check(r.Stop(false), text("not running", "未运行"), "aris agent start")
	notice := r.Notice("https://example.invalid")
	before, after, ok := strings.Cut(notice, "[2/2]")
	if !ok || !strings.Contains(before, "[1/2]") || !strings.Contains(after, text("connect", "连接")) {
		t.Fatalf("missing startup stages: %s", notice)
	}
	check(before, "Aris Agent", "https://example.invalid", "Codex", "Pi", "aris agent stop",
		text("permissions", "权限"), text("terminal", "终端"), text("titles", "标题"), text("archive", "归档"),
		text("models", "模型"), text("visible reasoning", "公开思考"), text("tool inputs and outputs", "工具输入输出"),
		text("online", "在线"), text("replay", "回放"))

	state.PID, state.Active = 5821, 1
	state.Version, state.CWD = "v1.2.0\u202e", "/code/测试\x1b[31m\t\r\u0085\u2028"
	state.Codex = agent.ToolStatus{Status: "ready", Workspaces: 3, Sessions: 12}
	state.Pi = agent.ToolStatus{Status: "degraded", Workspaces: 1, Sessions: 4, Skipped: 2}
	out := r.Status(state)
	check(out, text("Running", "运行中"), text("Reconnecting", "正在重连"), "PID", "5821", "v1.2.0", "/code/测试",
		text("Active tasks", "活动任务"), text("Scan error", "扫描异常"), "aris agent logs --level warn --tail 20")
	if strings.Contains(out, text("Stopped", "已停止")) || strings.Count(out, text("Not reported", "尚未上报")) != 2 {
		t.Fatalf("lost live process or unknown times: %s", out)
	}
	check(out, "\n\n"+text("Connection", "连接")+"\n  PID", "\n\n"+text("Tools", "工具")+"\n  "+text("Name", "名称"))
	checkToolColumns(t, out, text("Ready", "可用"), text("Scan error", "扫描异常"))
	if strings.Contains(out, "[31m") {
		t.Error("partial escape sequence in directory")
	}
	check(r.Start(state), text("existing", "已有实例"), text("Reconnecting", "正在重连"))
	state.Host, state.Name = "https://example.invalid", "test-host\x1b[2J\r"
	state.Connected = true
	state.LastHeartbeat = time.Date(2026, 12, 25, 14, 32, 6, 0, time.Local)
	state.LastSync = state.LastHeartbeat.Add(-time.Minute)
	state.Pi.Status, state.Pi.Skipped = "ready", 0
	check(r.Start(state), "Aris Agent", text("Connected", "已连接"), "test-host", "PID", "5821", "Codex", "Pi")
	out = r.Status(state)
	check(out, text("Connected", "已连接"), "14:32:06", "14:31:06")
	if strings.Contains(out, text("Reconnecting", "正在重连")) || strings.Contains(out, text("error", "异常")) {
		t.Fatalf("healthy status: %s", out)
	}
	state.Pi = agent.ToolStatus{Status: "missing"}
	state.LastIssue, state.SyncFailed, state.LogFailed = "approval_required", true, true
	check(r.Status(state), text("Not found", "未发现"), text("approval", "审批"), text("Sync error", "同步异常"),
		text("Log write failed", "日志写入失败"), "14:31:06", "aris agent logs")
	state.LastIssue = "private-unknown\x1b[2J"
	state.CWD = strings.Repeat("/目录", 22)
	for _, width := range []int{24, 40, 56} {
		r.Width = width
		out = r.Status(state)
		check(out, text("Running", "运行中"), "Codex", "Pi", "aris agent logs", text("Skipped", "跳过"),
			"5821 (v1.2.0)", text("Not found", "未发现"))
		if strings.Contains(out, text("Start directory", "启动目录")+"\n\n") {
			t.Errorf("blank line between field and path at width %d", width)
		}
		check(r.Notice(state.Host), "aris agent stop")
		for line := range strings.SplitSeq(r.Notice(state.Host), "\n") {
			if line != "" && !strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "Aris Agent") &&
				!strings.HasPrefix(line, "[") && line != text("Access and permissions", "访问与权限") {
				t.Errorf("notice continuation lost indentation at %d: %q", width, line)
			}
		}
		check(r.Start(state), "aris agent status")
		check(r.Stop(false), "aris agent start")
		for _, rendered := range []string{out, r.Notice(state.Host), r.Start(state), r.Stop(false)} {
			for line := range strings.SplitSeq(rendered, "\n") {
				if lipgloss.Width(line) > width {
					t.Errorf("line wider than %d: %q", width, line)
				}
			}
		}
	}
}

func TestAgentRenderLog(t *testing.T) {
	t.Parallel()
	r := agent.Renderer{Width: 24}
	entry := agent.LogEntry{
		Time:  time.Date(2026, 12, 25, 14, 32, 6, 0, time.Local).UTC(),
		Level: "warn", Event: "tool_degraded", Tool: "codex", Workspaces: 3, Sessions: 12, Skipped: 2,
	}
	out := r.Log(entry)
	for _, want := range []string{
		"2026-12-25T14:32:06.000", "\tWARN\tagent\ttool_degraded\t",
		`"tool": "codex"`, `"workspaces": 3`, `"sessions": 12`, `"skipped": 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	entry.Workspaces, entry.Sessions = 0, 0 // 降级事件只有跳过数，目录和会话未测量。
	out = r.Log(entry)
	if !strings.Contains(out, `"skipped": 2`) || strings.Contains(out, "workspaces") || strings.Contains(out, "sessions") {
		t.Errorf("invented scan counts: %q", out)
	}
	entry = agent.LogEntry{Time: entry.Time, Level: "error", Event: "task_failed", Tool: "pi"}
	for _, reason := range []string{"queue_timeout", "interrupted", "target_changed", "busy", "unsupported", "approval_required", "native_error", "output_limit", "history_changed"} {
		entry.Reason = reason
		out = r.Log(entry)
		if !strings.Contains(out, "\tERROR\tagent\ttask_failed\t") || !strings.Contains(out, `"tool": "pi"`) ||
			!strings.Contains(out, `"reason": "`+reason+`"`) || strings.ContainsAny(out, "\n\r\x1b") {
			t.Errorf("%s: %q", reason, out)
		}
	}
	entry.Event = "private-message"
	if out := r.Log(entry); out != "" {
		t.Fatalf("rendered unsafe event: %q", out)
	}
}

func checkToolColumns(t *testing.T, out, ready, degraded string) {
	t.Helper()
	var statusCol, lastCol, rows int
	for line := range strings.SplitSeq(out, "\n") {
		for _, label := range []string{ready, degraded} {
			if before, _, ok := strings.Cut(line, label); ok {
				if rows == 0 {
					statusCol, lastCol = lipgloss.Width(before), lipgloss.Width(line)
				}
				if statusCol != lipgloss.Width(before) || lastCol != lipgloss.Width(line) {
					t.Errorf("misaligned status or counts: %s", out)
				}
				rows++
			}
		}
	}
	if rows != 2 {
		t.Fatalf("expected both tool rows: %s", out)
	}
}
