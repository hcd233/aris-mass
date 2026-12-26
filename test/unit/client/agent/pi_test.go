package agent_test

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/agent/pi"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"golang.org/x/sys/unix"
)

func TestPiNativeSession(t *testing.T) { //nolint:paralleltest // 根目录优先级测试通过 t.Setenv 固定隔离 HOME。
	if len(os.Args) >= 4 && os.Args[2] == "--" {
		piServer(t, os.Args[3:])
		return
	}
	t.Run("根目录", piRoots)
	for name, test := range map[string]func(*testing.T){
		"扫描和当前分支":    piBranch,
		"半行和链接":      piPartial,
		"历史游标换支":     piCursor,
		"历史时间回拨不发送":  piHistoryClockRollback,
		"损坏和重复标识":    piInvalid,
		"发送和自动重试":    piSend,
		"自身写入与外部修改":  piContinueAfterWrite,
		"写入期间外部追加":   piConcurrentWrite,
		"并行写入期间独立重扫": piRescanDuringWrite,
		"重扫复用元数据与锁":  piRescanCache,
		"新建首次落盘期间重扫": piRescanDuringCreate,
		"已有输出后自动重试":  piPartialRetry,
		"不明确的消息只读":   piReadOnly,
		"损坏记录计数与降级":  piDamaged,
		"创建绑定与落盘":    piCreate,
		"标题双重核实":     piRename,
		"中断只发送一次":    piAbort,
		"失败不报完成":     piRejected,
		"命令和绝对路径":    piCommands,
		"归档并恢复":      piArchive,
		"归档失败保留原件":   piArchiveFail,
		"阻塞写入":       piBlocked,
		"回调期间出现硬链接":  piMutated,
		"拒绝不明确结构":    piUnknown,
		"空回复无法完成":    piEmpty,
		"出现同名会话":     piDuplicate,
		"最后一条仍在等待回复": piBusyTail,
		"回复后追加失败":    piLateFailure,
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); test(t) })
	}
}

func piContinueAfterWrite(t *testing.T) {
	t.Helper()
	for _, action := range []string{"send", "rename"} {
		f := newPiCase(t, action, "")
		c, next := f.writeBeforeArchive(t)
		if _, err := c.Resolve(next); err != nil {
			t.Errorf("%s 后未能立即归档 %v", action, err)
			continue
		}
		c.Finish(next)
		other := strings.NewReplacer("@parent", "g", `"j"`, `"external"`).Replace(f.lines["title"][0])
		piAppend(t, f.path, other)
		next.TaskID = uuid.NewString()
		if _, err := c.Resolve(next); !errors.Is(err, native.ErrTargetChanged) {
			t.Fatal("外部追加后仍允许归档", action, err)
		}
	}
}

func piConcurrentWrite(t *testing.T) {
	t.Helper()
	for _, tc := range []struct{ action, mode string }{
		{"rename", "concurrent"}, {"send", "concurrent"},
		{"rename", "wrong_parent"}, {"send", "rewrite"},
	} {
		f := newPiCase(t, tc.action, tc.mode)
		c, next := f.writeBeforeArchive(t)
		if _, err := c.Resolve(next); !errors.Is(err, native.ErrTargetChanged) {
			t.Errorf("%v 期间的外部变动未经重扫便允许归档 %v", tc, err)
		}
	}
}

// 完成一次已确认的操作，下一轮 poll 之前立即尝试归档，排除定时重扫的影响。
func (f *piCase) writeBeforeArchive(t *testing.T) (*agent.Catalog, wire.TaskInput) {
	t.Helper()
	c := piReadyCatalog(t, f, nil)
	target, err := c.Resolve(f.task)
	if err != nil {
		t.Fatal(err)
	}
	f.target = target
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	if len(f.events) == 0 || f.events[len(f.events)-1].Type != "done" {
		t.Fatal("已核实的本次动作应保留成功回执", f.task.Action)
	}
	c.Finish(f.task)
	next := f.task
	next.TaskID, next.Action, next.Text, next.Title = uuid.NewString(), "archive", "", ""
	return c, next
}

func piCatalog(f *piCase, reports chan<- wire.ReportInput) *agent.Catalog {
	binary, root := f.target.Binary, f.root
	return agent.NewCatalog(agent.CatalogInput{
		CWD: f.target.CWD, BootID: uuid.NewString(),
		Registration: wire.RegisterResult{MachineID: f.task.MachineID, CatalogRevisions: map[string]int64{"pi": 0}},
		Discover: func(name string) native.Adapter {
			if name != "pi" {
				return nil
			}
			return pi.New(binary, root)
		},
		Report: func(ctx context.Context, in wire.ReportInput) (wire.ReportResult, error) {
			if reports != nil && in.Harness == "pi" {
				select {
				case reports <- in:
				case <-ctx.Done():
					return wire.ReportResult{}, ctx.Err()
				}
			}
			return wire.ReportResult{Generation: in.Generation, NextPart: in.Parts, Committed: true}, nil
		},
	})
}

func piReadyCatalog(t *testing.T, f *piCase, reports chan<- wire.ReportInput) *agent.Catalog {
	t.Helper()
	c := piCatalog(f, reports)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	waitPiCatalog(t, c)
	return c
}

func waitPiCatalog(t *testing.T, c *agent.Catalog) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	tick := time.Tick(10 * time.Millisecond)
	for c.Status("pi").Status != "ready" {
		select {
		case <-deadline:
			t.Fatal("Pi 扫描未完成", c.Status("pi"))
		case <-tick:
		}
	}
}

type piCase struct {
	dir, root, path string
	lines           map[string][]string
	target          native.Target
	task            wire.TaskInput
	events          []wire.Event
}

func newPiCase(t *testing.T, action, mode string) *piCase {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "sessions")
	path := filepath.Join(root, "encoded", "s.jsonl")
	cwd := filepath.Join(dir, "project")
	for _, d := range []string{cwd, filepath.Dir(path)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "pi")
	script := `#!/bin/sh
export HOME="${0%/*}"
export PI_CODING_AGENT_DIR="$HOME/.pi/agent"
export PI_CODING_AGENT_SESSION_DIR="$HOME/sessions"
exec '` + strings.ReplaceAll(exe, "'", `'\''`) + `' -test.run='^TestPiNativeSession$' -- "$@"
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil { //nolint:gosec // 仅临时测试可执行文件。
		t.Fatal(err)
	}
	raw, err := os.ReadFile("fixtures/pi.json")
	if err != nil {
		t.Fatal(err)
	}
	data := map[string][]sonic.NoCopyRawMessage{}
	if err := sonic.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("fixtures/pi_models.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := sonic.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	lines := map[string][]string{}
	for key, group := range data {
		for _, v := range group {
			line := strings.NewReplacer("@cwd", cwd, "@file", path, "\n", "").Replace(string(v))
			lines[key] = append(lines[key], line)
		}
	}
	encoded, err := sonic.Marshal(lines)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frames"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte(mode), 0o600); err != nil {
		t.Fatal(err)
	}
	target := native.Target{
		Adapter: pi.New(binary, root), Binary: binary, CWD: cwd, RecordedCWD: cwd, File: path, NativeID: "local",
		MachineID: strings.Repeat("a", 64), Harness: "pi", Capabilities: []string{action},
	}
	target.DirInfo, err = os.Stat(cwd)
	if err != nil {
		t.Fatal(err)
	}
	target.BinaryInfo, err = os.Stat(binary)
	if err != nil {
		t.Fatal(err)
	}
	in := wire.TaskInput{
		TaskID: "a0c36e4b-ec0a-4a2e-8bbb-2db7a5be0123", Action: action, Harness: "pi",
		MachineID: target.MachineID, WorkspaceID: native.WorkspaceID("pi", cwd),
	}
	f := &piCase{dir: dir, root: root, path: path, target: target, lines: lines, task: in}
	if action == "create" {
		f.target.File, f.target.NativeID, f.target.RecordedCWD = "", "", ""
	} else {
		f.replace(t, strings.Join(lines["session"], "\n")+"\n")
		f.task.SessionID = native.SessionID("pi", in.WorkspaceID, target.NativeID)
	}
	if action == "create" || action == "send" {
		f.task.Text = "继续"
	}
	if action == "create" || action == "rename" {
		f.task.Title = "新名"
	}
	return f
}

func (f *piCase) replace(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(f.path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	f.target.FileInfo = info
}

func (f *piCase) scan(t *testing.T) native.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := f.target.Adapter.Scan(ctx, f.target.CWD)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *piCase) run(t *testing.T, stop bool) error {
	t.Helper()
	f.events = nil
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	return f.target.Adapter.Run(ctx, f.target, f.task, func(e wire.Event) error {
		if e.Seq != 0 {
			t.Fatal("不应分配序号")
		}
		f.events = append(f.events, e)
		if stop && e.Type == "delta" {
			cancel()
		}
		return nil
	})
}

func (f *piCase) check(t *testing.T, want string) {
	t.Helper()
	kinds := []string{}
	for _, e := range f.events {
		kinds = append(kinds, e.Type)
	}
	if strings.Join(kinds, ",") != want {
		t.Fatalf("事件 %v，预期 %s", kinds, want)
	}
}

func (f *piCase) calls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "calls"))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func piServer(t *testing.T, args []string) {
	t.Helper()
	dir, err := filepath.Abs("..")
	if err != nil || dir != os.Getenv("HOME") {
		t.Fatal("非隔离 HOME")
	}
	raw, err := os.ReadFile("../frames")
	if err != nil {
		t.Fatal(err)
	}
	frames := map[string][]string{}
	if err := sonic.Unmarshal(raw, &frames); err != nil {
		t.Fatal(err)
	}
	flag, err := os.ReadFile("../mode")
	if err != nil {
		t.Fatal(err)
	}
	mode := string(flag)
	if slices.Equal(args, []string{"--version"}) {
		ver := "1.6.1"
		if mode == "old" {
			ver = "1.4.0"
		}
		_, _ = os.Stdout.WriteString(ver + "\n")
		if err := os.Stdout.Close(); err != nil {
			t.Fatal(err)
		}
		return
	}
	path := filepath.Join(dir, "sessions", "encoded", "s.jsonl")
	created := len(args) == 2
	if !slices.Equal(args, []string{"--mode", "rpc"}) && !slices.Equal(args, []string{"--mode", "rpc", "--session", path}) {
		t.Fatal("参数错误")
	}
	if cwd, _ := os.Getwd(); cwd != filepath.Join(dir, "project") {
		t.Fatal("工作目录错误")
	}
	calls, err := os.OpenFile("../calls", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer calls.Close()
	stub := piStub{frames: frames, mode: mode, path: path, created: created, name: "原名", parent: "g",
		provider: "stub", level: "low"}
	if created {
		stub.name = ""
	}
	stub.serve(t, calls)
}

type piStub struct {
	frames                   map[string][]string
	path, mode, name, parent string
	provider, level          string
	created                  bool
}

func piCommand(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	var cmd struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Name     string `json:"name"`
		Provider string `json:"provider"`
		ModelID  string `json:"modelId"`
		Level    string `json:"level"`
		Persist  *bool  `json:"persist"`
		Message  string `json:"message"`
		Canceled bool   `json:"cancelled"` //nolint:misspell // 核对 Pi 实际接受的字段名。
	}
	if sonic.Unmarshal(raw, &cmd) != nil || cmd.ID == "" {
		t.Fatal("缺少命令标识")
	}
	if cmd.Type == "extension_ui_response" && (cmd.ID != "req" || !cmd.Canceled) {
		t.Fatal("未取消权限请求")
	}
	if cmd.Persist != nil || cmd.Type == "set_model" && (cmd.Provider != "other" || cmd.ModelID != "local") ||
		cmd.Type == "set_thinking_level" && cmd.Level != "high" {
		t.Fatal("选模参数错误或持久化了配置")
	}
	return map[string]string{"type": cmd.Type, "id": cmd.ID, "name": cmd.Name, "message": cmd.Message}
}

func (s *piStub) serve(t *testing.T, calls *os.File) {
	t.Helper()
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		req := piCommand(t, sc.Bytes())
		if _, err := calls.WriteString(req["type"] + " "); err != nil {
			t.Fatal(err)
		}
		if req["type"] == "extension_ui_response" {
			continue
		}
		if req["type"] == "get_available_models" && s.mode == "disconnect" {
			return
		}
		for _, line := range s.response(t, req) {
			frame := strings.NewReplacer("@id", req["id"], "@prompt", req["message"], "@name", s.name).Replace(line)
			if _, err := os.Stdout.WriteString(s.change(frame) + "\n"); err != nil {
				return
			}
		}
		switch s.mode {
		case "blocked":
			<-time.After(30 * time.Second)
		case "accepted", "retry", "unsettled", "terminatingUnsettled":
			if req["type"] == "prompt" {
				return
			}
		}
	}
}

func (s *piStub) response(t *testing.T, req map[string]string) []string {
	t.Helper()
	switch req["type"] {
	case "get_state":
		if s.mode == "concurrent" && s.name == "新名" {
			// 改名已经写入，另一个终端在 get_state 返回前追加一轮完整问答。
			s.external(t, "j")
		}
		if s.modelsEnabled() {
			return []string{strings.NewReplacer("@provider", s.provider, "@level", s.level).Replace(s.frames["selection"][0])}
		}
		return s.frames["state"]
	case "get_available_models", "get_available_thinking_levels", "set_model", "set_thinking_level":
		return s.selection(t, req["type"])
	case "get_commands":
		return s.frames["commands"]
	case "set_session_name":
		s.name = req["name"]
		if s.mode == "wrong_parent" {
			s.parent = "f"
		}
		if s.mode != "no_title" {
			piAppend(t, s.path, strings.ReplaceAll(s.frames["title"][0], "@parent", s.parent))
		}
		s.afterName(t)
		if s.mode == "stale_title" {
			s.name = "原名"
		}
		return s.frames["rename"]
	case "abort":
		return s.frames["abort"]
	case "prompt":
		if s.modelsEnabled() {
			return s.structured(t)
		}
		lines := s.frames["generate"]
		switch s.mode {
		case "blockedPrompt":
			// 重扫仍需响应模型探测，只让新建任务等待首次落盘。
			return nil
		case "approval":
			return s.frames["approval"]
		case "accepted":
			return lines[:3]
		case "retry":
			return lines[:6]
		case "missing":
			return lines
		case "partial", "empty":
			lines = slices.Replace(lines, 4, 5, s.frames["partial"]...)
		}
		s.save(t, req["message"])
		return lines
	default:
		t.Fatal("意外命令")
	}
	return nil
}

func (s *piStub) external(t *testing.T, parent string) {
	t.Helper()
	body := strings.NewReplacer("@prompt", "另一终端", `"g"`, strconv.Quote(parent),
		`"h"`, `"external-user"`, `"i"`, `"external-assistant"`).Replace(strings.Join(s.frames["saved"], "\n"))
	piAppend(t, s.path, body)
}

func (s *piStub) save(t *testing.T, prompt string) {
	t.Helper()
	body := strings.ReplaceAll(strings.Join(s.frames["saved"], "\n"), "@prompt", prompt)
	if s.created {
		piAppend(t, s.path, s.frames["session"][0])
		body = strings.ReplaceAll(body, `"parentId":"g"`, `"parentId":null`)
	}
	switch s.mode {
	case "concurrent":
		// 另一轮也从旧叶分叉，当前分支的可见内容仍与 RPC 完全一致。
		s.external(t, s.parent)
	case "largeBranch":
		for i := range 9 {
			line := strings.Replace(s.frames["session"][4], `"id":"d"`, `"id":"side-`+strconv.Itoa(i)+`"`, 1)
			piAppend(t, s.path, strings.Replace(line, "工具结果", strings.Repeat("x", 4<<20), 1))
		}
	case "badBranch":
		line := strings.Replace(s.frames["session"][2], `"id":"b"`, `"id":"bad"`, 1)
		piAppend(t, s.path, strings.Replace(line, `[{"type":"text","text":"放弃的分支"}]`, `42`, 1))
	case "rewrite":
		// 旧标题被等长替换，追加的行数和本轮消息都正常。
		prior := strings.Replace(strings.Join(s.frames["session"], "\n"), "原名", "改名", 1)
		if err := os.WriteFile(s.path, []byte(prior+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	case "wrong_user":
		body = strings.ReplaceAll(body, prompt, "错轮")
	case "wrong_reply":
		body = strings.ReplaceAll(body, "量", "错")
	case "wrong_time":
		body = strings.ReplaceAll(body, `"timestamp":9`, `"timestamp":10`)
	case "failed":
		body = strings.ReplaceAll(body, `"stop"`, `"error"`)
	case "tail_failure":
		body += "\n" + strings.NewReplacer(`"parentId":"h"`, `"parentId":"i"`, `"id":"i"`, `"id":"z"`, `"stop"`, `"error"`).Replace(s.frames["saved"][1])
	case "empty":
		body = s.change(body)
	case "partial":
		reply := s.frames["saved"][1]
		next := strings.ReplaceAll(reply, `"parentId":"h"`, `"parentId":"failed"`)
		body = strings.ReplaceAll(body, reply, s.frames["partialSaved"][0]+"\n"+next)
	}
	piAppend(t, s.path, body)
	s.parent = "i"
}

func (s *piStub) change(frame string) string {
	switch s.mode {
	case "empty":
		return strings.NewReplacer("增", "", "量", "").Replace(frame)
	case "handled", "queued":
		return strings.ReplaceAll(frame, "started", s.mode)
	case "busy":
		return strings.ReplaceAll(frame, `"isStreaming":false`, `"isStreaming":true`)
	case "aborted":
		return strings.ReplaceAll(frame, `"aborted":false`, `"aborted":true`)
	case "other":
		return strings.ReplaceAll(frame, `"sessionId":"local"`, `"sessionId":"other"`)
	case "other_path":
		return strings.ReplaceAll(frame, "s.jsonl", "different.jsonl")
	case "err":
		return strings.ReplaceAll(frame, `"stopReason":"stop"`, `"stopReason":"error"`)
	}
	return frame
}

func piAppend(t *testing.T, path, line string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600) //nolint:gosec // 临时目录中由测试创建的合成会话。
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}
func piRoots(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	home := filepath.Join(f.dir, "home")
	agent := filepath.Join(home, ".pi", "agent")
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", f.root)
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(f.dir, "alt"))
	for i, path := range []string{f.root, filepath.Join(f.dir, "alt", "sessions"), filepath.Join(agent, "sessions")} {
		if i == 1 {
			t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
		}
		if i == 2 {
			t.Setenv("PI_CODING_AGENT_DIR", "")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			if err := os.Rename(f.root, path); err != nil {
				t.Fatal(err)
			}
			f.root = path
		}
		f.target.Adapter = pi.New(f.target.Binary, "")
		s := f.scan(t)
		if len(s.Sessions) != 1 || s.Sessions[0].File != filepath.Join(path, "encoded", "s.jsonl") {
			t.Fatal(i)
		}
	}
}

func piRescanDuringWrite(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "")
	other := filepath.Join(f.root, "other.jsonl")
	body := strings.Join(f.lines["session"], "\n") + "\n"
	if err := os.WriteFile(other, []byte(strings.Replace(body, `"local"`, `"other"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	reports := make(chan wire.ReportInput, 2)
	c := piReadyCatalog(t, f, reports)
	<-reports
	target, err := c.Resolve(f.task)
	if err != nil {
		t.Fatal(err)
	}
	second := f.task
	second.TaskID = uuid.NewString()
	second.SessionID = native.SessionID("pi", second.WorkspaceID, "other")
	if _, err := c.Resolve(second); err != nil {
		t.Fatal(err)
	}
	// A 的 JSONL 正在追加，不能用中间内容替换已验证的标题或撤销 B 的能力。
	piAppend(t, f.path, "{")
	c.Finish(second)
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 0, "pi": 1})
	select {
	case report := <-reports:
		if report.Status != "ready" || len(report.Sessions) != 2 || c.Skipped("pi") != 0 {
			t.Fatal("重扫将自己的写入当作损坏文件", report)
		}
		for _, row := range report.Sessions {
			if row.SessionID == f.task.SessionID {
				if !row.Busy || row.Title != "原名" || len(row.Capabilities) != 0 {
					t.Fatal("写入中须保留原标题并标忙", row)
				}
			} else if row.SessionID != second.SessionID || !slices.Contains(row.Capabilities, "send") {
				t.Fatal("另一会话必须可用", row)
			}
		}
	case <-time.After(15 * time.Second):
		t.Fatal("另一会话完成后未重扫")
	}
	f.replace(t, body+strings.ReplaceAll(f.lines["title"][0], "@parent", "g")+"\n")
	target.RecordWrite(f.target.FileInfo)
	c.Finish(f.task)
	f.task.TaskID = uuid.NewString()
	if _, err := c.Resolve(f.task); err != nil {
		t.Fatal("丢失原先句柄或核验后的回写", err)
	}
	c.Finish(f.task)
}

func piRescanDuringCreate(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "create", "blockedPrompt")
	reports := make(chan wire.ReportInput, 2)
	c := piCatalog(f, reports)
	r := newRunnerCase(t)
	runner := agent.NewRunner(agent.RunnerInput{
		Catalog: c, Paths: r.paths, Config: r.cfg, Source: r.paths.ConfigFile(), Poll: r.poll, Event: r.event,
	})
	ctx, cancel := context.WithCancel(t.Context())
	go func() { r.done <- runner.Run(ctx) }()
	defer func() { cancel(); <-r.done }()
	waitPiCatalog(t, c)
	<-reports
	<-r.polls
	revisions := map[string]int64{"codex": 0, "pi": 0}
	r.replies <- pollReply{out: wire.PollResult{
		Task: &f.task, ServerTime: time.Now(), CatalogRevisions: revisions,
		Leases: []wire.Lease{{TaskID: f.task.TaskID, RemainingMs: 60000}},
	}}
	select {
	case batch := <-r.batches:
		if batch.Events[0].Type != "bound" {
			t.Fatal("新建未绑定", batch.Events)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("未收到绑定事件")
	}
	// 首次落盘时还没有任何已验证的旧句柄，不能把半成品发布为可操作会话。
	f.replace(t, "{\n")
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 0, "pi": 1})
	select {
	case report := <-reports:
		if report.Status != "ready" || len(report.Sessions) != 0 || c.Skipped("pi") != 0 {
			t.Fatal("解析了正在首次落盘的文件", report)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("已绑定的创建不应阻塞其他会话的重扫")
	}
}

func piRescanCache(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	original := f.scan(t).Sessions[0]
	file, err := os.Open(f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	// 记录访问时间而不手动修改文件属性；Chtimes 本身也会更新 ctime。
	var before unix.Stat_t
	if err := unix.Stat(f.path, &before); err != nil {
		t.Fatal(err)
	}
	if row := f.scan(t).Sessions[0]; !row.Busy || !slices.Equal(row.Capabilities, []string{"history"}) {
		t.Fatal("缓存命中时忽略了新锁", row)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if row := f.scan(t).Sessions[0]; row.Busy || !slices.Contains(row.Capabilities, "send") {
		t.Fatal("解锁后仍复用旧能力", row)
	}
	var stat unix.Stat_t
	if err := unix.Stat(f.path, &stat); err != nil || stat.Atim != before.Atim {
		t.Error("重扫读取了未变化的 JSONL 正文", err)
	}
	old := time.Unix(946684800, 0)
	body := strings.Replace(strings.Join(f.lines["session"], "\n"), "原名", "改名", 1) + "\n"
	if err := os.WriteFile(f.path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(f.path, old, original.FileInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if row := f.scan(t).Sessions[0]; row.Title != "改名" || !os.SameFile(row.FileInfo, original.FileInfo) {
		t.Fatal("原地等长改写并恢复 mtime 后仍在使用旧元数据")
	}
	if err := os.Rename(f.path, f.path+".old"); err != nil {
		t.Fatal(err)
	}
	f.replace(t, body)
	if err := os.Chtimes(f.path, old, original.FileInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if row := f.scan(t).Sessions[0]; row.Title != "改名" || os.SameFile(row.FileInfo, original.FileInfo) {
		t.Fatal("同长同修改时间的替换文件不能命中缓存", row)
	}
}

func piBranch(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	s := f.scan(t)
	if s.Status != "ready" || s.Version != "1.6.1" || len(s.Sessions) != 1 || !slices.Contains(s.Capabilities, "create") {
		t.Fatal(s)
	}
	one := s.Sessions[0]
	if one.ID != "local" || one.CWD != f.target.CWD || one.Title != "原名" || !os.SameFile(one.FileInfo, f.target.FileInfo) || !slices.Contains(one.Capabilities, "send") {
		t.Fatal(one)
	}
	before := f.calls(t)
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "history,done")
	msg := f.events[0].Messages
	if len(msg) != 2 || msg[0].Text != "问题" || msg[1].Text != "当前回复" || msg[0].MessageID == msg[1].MessageID || f.calls(t) != before {
		t.Fatal(msg)
	}
	if err := os.Remove(f.target.CWD); err != nil {
		t.Fatal(err)
	}
	f.target.DirInfo = nil
	if err := f.run(t, false); err != nil || !reflect.DeepEqual(f.events[0].Messages, msg) {
		t.Fatal(err)
	}
}

func piPartial(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	f.replace(t, strings.Join(f.lines["session"], "\n")+"\n"+f.lines["saved"][0][:15])
	if err := os.Symlink(f.path, filepath.Join(f.root, "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(f.path), filepath.Join(f.root, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(f.root, "pipe.jsonl"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := f.scan(t)
	if len(s.Sessions) != 1 || !slices.Equal(s.Sessions[0].Capabilities, []string{"history"}) {
		t.Fatal(s.Sessions)
	}
	if err := f.run(t, false); err != nil || len(f.events[0].Messages) != 2 {
		t.Fatal(err)
	}
	f.task.Action = "archive"
	f.target.Capabilities = []string{"archive"}
	if err := f.run(t, false); err == nil || !f.target.CheckFile() {
		t.Fatal("半行归档")
	}
}

func piCursor(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	lines := slices.Clone(f.lines["session"][:3])
	parent := "b"
	for i := range 49 {
		id := "p" + strconv.Itoa(i)
		line := strings.NewReplacer(`"id":"c"`, `"id":"`+id+`"`, `"parentId":"a"`, `"parentId":"`+parent+`"`).Replace(f.lines["session"][3])
		lines = append(lines, line)
		parent = id
	}
	f.replace(t, strings.Join(lines, "\n")+"\n")
	if err := f.run(t, false); err != nil || f.events[0].Before == nil || len(f.events[0].Messages) != 50 {
		t.Fatal(err)
	}
	f.task.Before = *f.events[0].Before
	if err := f.run(t, false); err != nil || len(f.events[0].Messages) != 1 {
		t.Fatal(err)
	}
	id := f.events[0].Messages[0].MessageID
	f.replace(t, strings.Join(append(lines, f.lines["session"][3]), "\n")+"\n")
	if err := f.run(t, false); !errors.Is(err, native.ErrHistoryChanged) || len(f.events) != 0 {
		t.Fatal(err)
	}
	f.task.Before = ""
	if err := f.run(t, false); err != nil || f.events[0].Messages[0].MessageID != id {
		t.Fatal(err)
	}
}

func piInvalid(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "archive", "")
	saved := strings.Join(f.lines["session"], "\n") + "\n"
	for _, body := range []string{
		saved + f.lines["session"][1] + "\n",
		saved + f.lines["session"][0] + "\n",
		saved + "{\n",
		strings.Replace(saved, `"parentId":"d"`, `"parentId":"z"`, 1),
		strings.Replace(saved, `"version":3`, `"version":99`, 1),
		strings.Replace(saved, `"id":"local"`, `"id":"x"`, 1),
		strings.Replace(saved, f.target.CWD, "/other", 1),
	} {
		f.replace(t, body)
		if err := f.run(t, false); err == nil || !f.target.CheckFile() {
			t.Fatal("意外归档")
		}
	}
	f = newPiCase(t, "history", "old")
	if s := f.scan(t); !slices.Equal(s.Capabilities, []string{"history"}) {
		t.Fatal(s.Capabilities)
	}
}

func piHistoryClockRollback(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "")
	body := strings.Join(f.lines["session"], "\n") + "\n"
	f.replace(t, strings.Replace(body, "T00:00:03Z", "T00:00:00Z", 1))
	if err := f.run(t, false); err == nil || strings.Contains(f.calls(t), "prompt") || len(f.events) != 0 {
		t.Fatal("历史页时间倒序时不应发送事件或运行 prompt", err, f.calls(t))
	}
}

func piSend(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "history,user,delta,delta,done")
	e := f.events
	if len(e[0].Messages) != 2 || e[1].Text != "继续" || e[2].Text+e[3].Text != "增量" || e[2].MessageID == "" || e[2].MessageID != e[3].MessageID || e[4].SessionID != f.task.SessionID {
		t.Fatal(e)
	}
	if strings.Count(f.calls(t), "prompt") != 1 {
		t.Fatal(f.calls(t))
	}
}

func piPartialRetry(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "partial")
	if err := f.run(t, false); err != nil || f.calls(t) != "get_state prompt" {
		t.Fatal("应等到重试完成", err, f.calls(t))
	}
	f.check(t, "history,user,delta,delta,delta,done")
	first, next, last := f.events[2], f.events[3], f.events[4]
	if first.Text != "未完成" || first.MessageID == "" || first.MessageID == next.MessageID {
		t.Fatal("重试复用了失败消息标识")
	}
	if next.Text+last.Text != "增量" || next.MessageID == "" || next.MessageID != last.MessageID {
		t.Fatal("重试回复未独立聚合")
	}
	if s := f.scan(t); len(s.Sessions) != 1 || !slices.Contains(s.Sessions[0].Capabilities, "send") {
		t.Fatal("重试成功后不可继续")
	}
}

func piCreate(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "create", "")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "bound,user,delta,delta,done")
	done := f.events[4]
	if f.events[0].SessionID != native.SessionID("pi", f.task.WorkspaceID, "local") || done.SessionID != f.events[0].SessionID || done.Title != "新名" {
		t.Fatal(done)
	}
	if s := f.scan(t); len(s.Sessions) != 1 || s.Sessions[0].Title != "新名" {
		t.Fatal(s)
	}
	f = newPiCase(t, "create", "missing")
	if err := f.run(t, false); err == nil {
		t.Fatal("无文件仍成功")
	}
}

func piRename(t *testing.T) {
	t.Helper()
	for _, mode := range []string{"", "no_title", "stale_title"} {
		f := newPiCase(t, "rename", mode)
		err := f.run(t, false)
		if mode == "" {
			if err != nil {
				t.Fatal(err)
			}
			f.check(t, "done")
			if f.events[0].Title != "新名" || f.calls(t) != "get_state set_session_name get_state" {
				t.Fatal(f.calls(t))
			}
		} else if err == nil || len(f.events) != 0 {
			t.Fatal(mode, err)
		}
	}
}

func piAbort(t *testing.T) {
	t.Helper()
	for _, mode := range []string{"", "approval"} {
		f := newPiCase(t, "send", mode)
		want := context.Canceled
		if mode != "" {
			want = native.ErrApprovalRequired
		}
		calls := "get_state prompt abort"
		if mode == "approval" {
			calls = "get_state prompt extension_ui_response abort"
		}
		if err := f.run(t, true); !errors.Is(err, want) || f.calls(t) != calls {
			t.Fatal(err, f.calls(t))
		}
	}
}

func piRejected(t *testing.T) {
	t.Helper()
	for _, mode := range []string{"other", "other_path", "busy", "handled", "queued", "missing", "wrong_user", "wrong_reply", "wrong_time", "failed", "err", "aborted", "retry", "accepted"} {
		f := newPiCase(t, "send", mode)
		if err := f.run(t, false); err == nil || slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" }) {
			t.Fatal(mode, err)
		}
		if (mode == "other" || mode == "other_path" || mode == "busy") && strings.Contains(f.calls(t), "prompt") {
			t.Fatal(mode)
		}
		if mode == "err" && f.calls(t) != "get_state prompt" {
			t.Fatal("失败结论应等待 agent_settled", f.calls(t))
		}
	}
}

func piCommands(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "")
	f.task.Text = "  /build task"
	if err := f.run(t, false); !errors.Is(err, native.ErrUnsupported) || strings.Contains(f.calls(t), "prompt") {
		t.Fatal(err, f.calls(t))
	}
	f.task.Text = "/tmp/repo/test.go 怎么改"
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
}

// 保留原来的活动分支，在旁支填充若干条小于单行限制的工具结果。
func piBudgetCase(t *testing.T, extra int) *piCase {
	t.Helper()
	f := newPiCase(t, "send", "")
	lines := f.lines["session"]
	left := (32 << 20) + extra
	for _, line := range lines {
		var entry struct {
			Message struct {
				Role    string                 `json:"role"`
				Content sonic.NoCopyRawMessage `json:"content"`
			} `json:"message"`
		}
		if err := sonic.UnmarshalString(line, &entry); err != nil {
			t.Fatal(err)
		}
		switch entry.Message.Role {
		case "user", "assistant", "toolResult":
			left -= len(entry.Message.Content)
		}
	}
	f.replace(t, strings.Join(lines[:4], "\n")+"\n")
	for i := 0; left > 0; i++ {
		size := min(4<<20, left)
		line := strings.Replace(lines[4], `"id":"d"`, `"id":"tool-`+strconv.Itoa(i)+`"`, 1)
		piAppend(t, f.path, strings.Replace(line, "工具结果", strings.Repeat("x", size-2), 1))
		left -= size
	}
	piAppend(t, f.path, strings.Join(lines[4:], "\n"))
	return f
}

func TestPiMetadataStructure(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"rename", "archive"} {
		for _, content := range []string{"42", `{}`, `[{"type":"text","text":7}]`} {
			t.Run(action+content, func(t *testing.T) {
				t.Parallel()
				f := newPiCase(t, action, "")
				body := strings.Join(f.lines["session"], "\n") + "\n"
				f.replace(t, strings.Replace(body, `[{"type":"text","text":"放弃的分支"}]`, content, 1))
				if s := f.scan(t); len(s.Sessions) != 0 || s.Skipped != 1 {
					t.Error("旁支结构损坏仍发布会话")
				}
				if err := f.run(t, false); !errors.Is(err, native.ErrTargetChanged) || !f.target.CheckFile() {
					t.Fatalf("损坏会话不得更改：%v", err)
				}
			})
		}
	}
}

func TestPiWriteBranchBudget(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"largeBranch", "badBranch"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newPiCase(t, "send", mode)
			var published bool
			f.target.RecordWrite = func(os.FileInfo) { published = true }
			err := f.run(t, false)
			if published || strings.Count(f.calls(t), "prompt") != 1 {
				t.Fatal("并发追加后不得更新快照或重发 prompt")
			}
			if mode == "badBranch" {
				if !errors.Is(err, native.ErrTargetChanged) {
					t.Fatal("不能忽略新旁支的结构损坏", err)
				}
				return
			}
			if err != nil {
				t.Fatal("无关旁支不应耗尽已写入回复的回读预算", err)
			}
			f.check(t, "history,user,delta,delta,done")
		})
	}
}

func TestPiTextBudget(t *testing.T) {
	t.Parallel()
	t.Run("超限仍可核实元数据和归档", func(t *testing.T) {
		t.Parallel()
		f := piBudgetCase(t, 1)
		s := f.scan(t).Sessions[0]
		if !slices.Equal(s.Capabilities, []string{"rename", "archive"}) {
			t.Errorf("超限不能承诺历史或续聊，实际能力：%v", s.Capabilities)
		}
		locked, err := os.Open(f.path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = locked.Close() }()
		if err := syscall.Flock(int(locked.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		if busy := f.scan(t).Sessions[0]; !busy.Busy || len(busy.Capabilities) != 0 {
			t.Fatal("缓存命中不能忽略外部写锁或恢复超限能力", busy.Capabilities)
		}
		if err := syscall.Flock(int(locked.Fd()), syscall.LOCK_UN); err != nil {
			t.Fatal(err)
		}
		f.target.FileInfo = s.FileInfo
		if err := f.run(t, false); !errors.Is(err, native.ErrOutputLimit) || strings.Contains(f.calls(t), "prompt") {
			t.Fatalf("旧清单不能绕过发送前预算检查：%v，调用：%s", err, f.calls(t))
		}
		f.task.Action, f.task.Text, f.target.Capabilities = "history", "", []string{"history"}
		if err := f.run(t, false); !errors.Is(err, native.ErrOutputLimit) || len(f.events) != 0 {
			t.Fatalf("旧清单不能绕过历史预算检查：%v", err)
		}
		f.target.Capabilities, f.task.Action, f.task.Title = s.Capabilities, "rename", "新名"
		if err := f.run(t, false); err != nil {
			t.Errorf("元数据改名失败：%v", err)
		}
		s = f.scan(t).Sessions[0]
		f.target.FileInfo = s.FileInfo
		f.task.Action, f.task.Title = "archive", ""
		if err := f.run(t, false); err != nil || f.target.CheckFile() {
			t.Fatalf("归档失败：%v", err)
		}
		f.check(t, "done")
	})
	t.Run("本轮回复跨过上限不影响已写入回执", func(t *testing.T) {
		t.Parallel()
		f := piBudgetCase(t, 0)
		s := f.scan(t).Sessions[0]
		if !slices.Contains(s.Capabilities, "send") || !slices.Contains(s.Capabilities, "history") {
			t.Fatal("恰好达上限仍应能读取和续聊", s.Capabilities)
		}
		f.target.FileInfo = s.FileInfo
		if err := f.run(t, false); err != nil {
			t.Fatalf("发送失败：%v，调用：%s", err, f.calls(t))
		}
		f.check(t, "history,user,delta,delta,done")
		if caps := f.scan(t).Sessions[0].Capabilities; !slices.Equal(caps, []string{"rename", "archive"}) {
			t.Error("跨限后重扫未撤回历史和续聊", caps)
		}
	})
}

func piArchive(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "archive", "")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "done")
	to := filepath.Join(f.root+".aris-archive", "encoded", "s.jsonl")
	info, err := os.Lstat(to)
	if err != nil || !os.SameFile(info, f.target.FileInfo) {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Dir(to), f.root + ".aris-archive"} {
		info, err := os.Lstat(d)
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatal(err)
		}
	}
	if f.target.CheckFile() || len(f.scan(t).Sessions) != 0 {
		t.Fatal("归档还在活动目录")
	}
	if err := os.Rename(to, f.path); err != nil || !f.target.CheckFile() || len(f.scan(t).Sessions) != 1 {
		t.Fatal(err)
	}
}

// 通过测试覆盖文件模拟跨设备移动，无需挂载磁盘或在生产代码中注入系统调用。
func TestPiCrossDevice(t *testing.T) {
	t.Parallel()
	if os.Getenv("ARIS_TEST_PI_EXDEV") != "1" {
		t.Skip("ARIS_TEST_PI_EXDEV=1 go test -overlay test/unit/client/agent/fixtures/pi_exdev.json " +
			"-run '^TestPiCrossDevice$' ./test/unit/client/agent/")
	}
	f := newPiCase(t, "archive", "")
	if err := f.run(t, false); !errors.Is(err, native.ErrUnsupported) || len(f.events) != 0 {
		t.Fatal("跨设备移动应报告不支持", err)
	}
	raw, err := os.ReadFile(f.path)
	if err != nil || string(raw) != strings.Join(f.lines["session"], "\n")+"\n" || !f.target.CheckFile() {
		t.Fatal("原件被移动或改写", err)
	}
}

func piArchiveFail(t *testing.T) {
	t.Helper()
	for _, mode := range []string{"collision", "busy", "changed", "link", "hardlink", "root"} {
		f := newPiCase(t, "archive", "")
		archive := f.root + ".aris-archive"
		to := filepath.Join(archive, "encoded", "s.jsonl")
		var err error
		switch mode {
		case "collision":
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				t.Fatal(err)
			}
			err = os.WriteFile(to, []byte("原有归档"), 0o600)
		case "busy":
			file, openErr := os.Open(f.path)
			if openErr != nil {
				t.Fatal(openErr)
			}
			t.Cleanup(func() { file.Close() })
			err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		case "changed":
			piAppend(t, f.path, f.lines["title"][0])
		case "link":
			err = os.Symlink(f.dir, archive)
		case "hardlink":
			err = os.Link(f.path, filepath.Join(f.dir, "alias"))
		case "root":
			f.target.Adapter = pi.New(f.target.Binary, filepath.Join(f.dir, "another"))
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := f.run(t, false); err == nil || len(f.events) != 0 {
			t.Fatal(mode)
		}
		if info, err := os.Stat(f.path); err != nil || !os.SameFile(info, f.target.FileInfo) {
			t.Fatal(mode, err)
		}
		if mode == "collision" {
			if b, err := os.ReadFile(to); err != nil || string(b) != "原有归档" {
				t.Fatal("覆盖归档")
			}
		}
	}
}

func piBlocked(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "blocked")
	f.events = runBlocked(t, f.target, f.task)
	f.check(t, "history,user")
}
func piMutated(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "")
	err := f.target.Adapter.Run(t.Context(), f.target, f.task, func(e wire.Event) error {
		if e.Type == "user" {
			return os.Link(f.path, filepath.Join(f.dir, "linked"))
		}
		return nil
	})
	if !errors.Is(err, native.ErrTargetChanged) || strings.Contains(f.calls(t), "prompt") {
		t.Fatal(err, f.calls(t))
	}
}

func piUnknown(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "archive", "")
	body := strings.Join(f.lines["session"], "\n") + "\n"
	f.replace(t, strings.Replace(body, "compaction", "new_unsupported_workflow", 1))
	if err := f.run(t, false); err == nil || !f.target.CheckFile() {
		t.Fatal("不能移动未知格式的会话")
	}
}

func piReadOnly(t *testing.T) {
	t.Helper()
	for _, change := range []struct{ from, to string }{
		{from: `"stopReason":"stop",`, to: ""},
		{from: `"stopReason":"stop"`, to: `"stopReason":"new"`},
		{from: `"stopReason":"stop"`, to: `"stopReason":"deferred"`},
		{from: `"role":"toolResult"`, to: `"role":"unrecognized"`},
	} {
		f := newPiCase(t, "archive", "")
		lines := f.lines["session"]
		tail := strings.ReplaceAll(strings.Join(lines[3:], "\n"), change.from, change.to)
		f.replace(t, strings.Join(lines[:3], "\n")+"\n"+tail+"\n")
		if err := f.run(t, false); err == nil || !f.target.CheckFile() || len(f.events) != 0 {
			t.Errorf("归档了不明消息 %q", change.to)
			continue
		}
		s := f.scan(t)
		if len(s.Sessions) != 1 || !slices.Equal(s.Sessions[0].Capabilities, []string{"history"}) {
			t.Fatal("应仅保留安全历史", change.to)
		}
		f.task.Action, f.target.Capabilities = "history", []string{"history"}
		if err := f.run(t, false); err != nil {
			t.Fatal(err)
		}
		f.check(t, "history,done")
		if messages := f.events[0].Messages; len(messages) != 2 || messages[1].Text != "当前回复" {
			t.Fatal("已知文本丢失或泄露未知角色内容", messages)
		}
	}
}

func piDamaged(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	bad := filepath.Join(f.root, "sensitive.jsonl")
	piAppend(t, bad, "{")
	s := f.scan(t)
	if s.Status != "ready" || len(s.Sessions) != 1 || s.Skipped != 1 {
		t.Fatal("跳过单个损坏文件并计数", s.Status, s.Skipped)
	}
	f.replace(t, "{\n")
	s = f.scan(t)
	if s.Status != "degraded" || len(s.Sessions) != 0 || len(s.Capabilities) != 0 || s.Skipped != 2 {
		t.Fatal("只有损坏文件时不能清空清单", s.Status, s.Skipped)
	}
}

func piEmpty(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "empty")
	if err := f.run(t, false); err == nil {
		t.Fatal("空输出却报告成功")
	}
}

func piDuplicate(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "")
	body := strings.Join(f.lines["session"], "\n") + "\n"
	if err := os.WriteFile(filepath.Join(f.root, "copy.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.target.Adapter.Scan(t.Context(), f.target.CWD); err == nil {
		t.Fatal("重复标识不应发布")
	}
}
func piBusyTail(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "archive", "")
	f.replace(t, strings.Join(f.lines["session"][:2], "\n")+"\n")
	if err := f.run(t, false); !errors.Is(err, native.ErrBusy) || !f.target.CheckFile() {
		t.Fatal("不能归档正在等回复的会话", err)
	}
	s := f.scan(t)
	if len(s.Sessions) != 1 || !s.Sessions[0].Busy || !slices.Equal(s.Sessions[0].Capabilities, []string{"history"}) {
		t.Fatal("未标记忙碌")
	}
}

func piLateFailure(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "tail_failure")
	if err := f.run(t, false); err == nil {
		t.Fatal("最终落盘失败仍成功")
	}
}
