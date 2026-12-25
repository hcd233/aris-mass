package agent_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/codex"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

func TestCodexNativeSession(t *testing.T) {
	t.Parallel()
	if len(os.Args) == 4 && os.Args[2] == "--" && os.Args[3] == "app-server" {
		codexServer(t)
		return
	}
	for name, test := range map[string]func(*testing.T){
		"扫描所有提供方与游标": codexScan,
		"重扫复核原生方法":   codexProbe,
		"回读缺少助手":     codexPersisted,
		"隐藏历史":       codexHiddenHistory,
		"隐藏增量和补齐":    codexHiddenOutput,
		"写入超时":       codexBlocked,
		"兼容性":        codexCompatibility,
		"只读可见历史":     codexHistory,
		"继续与去重":      codexSend,
		"创建后落盘才完成":   codexCreate,
		"改名与归档回读":    codexManage,
		"拒绝审批并取消":    codexStop,
		"失败与不兼容":     codexFailure,
		"历史边界与追加":    nativeHistory,
		"回调失败与目录替换":  codexCallback,
		"只回收自有进程组":   nativeProcesses,
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); test(t) })
	}
}

// 将该测试二进制作为独立 app-server。每次收到请求才送下一组帧。
func codexServer(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile("frames")
	if err != nil {
		t.Fatal(err)
	}
	var frames [][]sonic.NoCopyRawMessage
	if err := sonic.Unmarshal(raw, &frames); err != nil {
		t.Fatal(err)
	}
	log, err := os.Create("calls")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	scanner := bufio.NewScanner(os.Stdin)
	for i := 0; scanner.Scan(); i++ {
		line := scanner.Text()
		if _, err := log.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
		if i >= len(frames) {
			return
		}
		var call struct {
			ID sonic.NoCopyRawMessage `json:"id"`
		}
		if err := sonic.UnmarshalString(line, &call); err != nil {
			t.Fatal(err)
		}
		for _, frame := range frames[i] {
			if !writeCodexFrame(t, frame, call.ID) {
				return
			}
		}
	}
}

func writeCodexFrame(t *testing.T, frame, id sonic.NoCopyRawMessage) bool {
	t.Helper()
	var body string
	switch string(frame) {
	case `"invalidUTF8"`:
		body = "\xff"
	case `"overlong"`:
		body = strings.Repeat("x", 16<<20)
	case `"closeOutput"`:
		if err := os.Stdout.Close(); err != nil {
			t.Fatal(err)
		}
		return false
	case `"stopReading"`:
		<-time.After(30 * time.Second)
		return false
	default:
		body = strings.ReplaceAll(string(frame), `"@id"`, string(id))
		body = strings.ReplaceAll(body, "\n", "")
	}
	_, err := os.Stdout.WriteString(body + "\n")
	return err == nil
}

type codexCase struct {
	root   string
	target native.Target
	task   wire.TaskInput
	steps  []string
	events []wire.Event
}

func newCodexCase(t *testing.T, action, script string) *codexCase {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(root, "project")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, "codex")
	scriptBody := `#!/bin/sh
export HOME="${0%/*}"
export CODEX_HOME="$HOME/.codex"
cd "$HOME" || exit 1
exec '` + strings.ReplaceAll(testBinary, "'", `'\''`) + `' -test.run='^TestCodexNativeSession$' -- "$@"
`
	if err := os.WriteFile(binary, []byte(scriptBody), 0o700); err != nil { //nolint:gosec // 仅临时测试工具需要执行位。
		t.Fatal(err)
	}
	raw, err := os.ReadFile("fixtures/codex.json")
	if err != nil {
		t.Fatal(err)
	}
	var data map[string][]sonic.NoCopyRawMessage
	if err := sonic.UnmarshalString(strings.ReplaceAll(string(raw), "@cwd", cwd), &data); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(script, "initialize") {
		script = "initialize initialized config/read " + script
	}
	steps := strings.Fields(script)
	frames := make([][]sonic.NoCopyRawMessage, 0, len(steps))
	for _, key := range steps {
		if _, ok := data[key]; !ok {
			t.Fatal(key)
		}
		frames = append(frames, data[key])
	}
	raw, err = sonic.Marshal(frames)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "frames"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	target := native.Target{
		Adapter: codex.New(binary), CWD: cwd, RecordedCWD: cwd, Binary: binary, MachineID: strings.Repeat("a", 64),
		Harness: "codex", NativeID: "thread", Capabilities: []string{action},
	}
	target.DirInfo, err = os.Stat(cwd)
	if err != nil {
		t.Fatal(err)
	}
	target.BinaryInfo, err = os.Stat(binary)
	if err != nil {
		t.Fatal(err)
	}
	task := wire.TaskInput{
		TaskID: "90f505a8-2a28-47ef-82d0-0bdf1442d41d", MachineID: target.MachineID, Harness: target.Harness,
		Action: action, WorkspaceID: native.WorkspaceID(target.Harness, cwd),
	}
	task.SessionID = native.SessionID("codex", task.WorkspaceID, target.NativeID)
	switch action {
	case "create":
		task.SessionID, target.NativeID, target.RecordedCWD = "", "", ""
		task.Title = "新名"
		task.Text = "提交原文"
	case "send":
		task.Text = "提交原文"
	case "rename":
		task.Title = "新名"
	}
	return &codexCase{root: root, target: target, task: task, steps: steps}
}

func (f *codexCase) run(t *testing.T, stop bool) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	return f.target.Adapter.Run(ctx, f.target, f.task, func(e wire.Event) error {
		if e.Seq != 0 {
			t.Fatal("适配器不得分配序号")
		}
		f.events = append(f.events, e)
		if stop && e.Type == "delta" {
			cancel()
		}
		return nil
	})
}

func (f *codexCase) calls(t *testing.T) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.root, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	calls := []map[string]any{}
	methods := []string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var call map[string]any
		if err := sonic.UnmarshalString(line, &call); err != nil {
			t.Fatal(err)
		}
		name, _ := call["method"].(string)
		if name == "" {
			name = "reply"
		}
		calls = append(calls, call)
		methods = append(methods, name)
	}
	expected := slices.Clone(f.steps)
	for i, key := range expected {
		expected[i], _, _ = strings.Cut(key, "#")
	}
	if !slices.Equal(methods, expected) {
		t.Fatalf("调用顺序 %v 预期 %v", methods, expected)
	}
	return calls
}

func (f *codexCase) check(t *testing.T, types string) {
	t.Helper()
	actual := []string{}
	for _, e := range f.events {
		actual = append(actual, e.Type)
	}
	if strings.Join(actual, " ") != types {
		t.Fatalf("事件 %v 预期 %s", actual, types)
	}
}

func codexScan(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "", "thread/list thread/list#next thread/turns/list#probe model/list#unsupported")
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	snapshot, err := f.target.Adapter.Scan(ctx, f.target.CWD)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != "ready" || snapshot.Version != "0.180.0-alpha.5" || snapshot.Binary != f.target.Binary || len(snapshot.Sessions) != 3 {
		t.Fatalf("清单错误 %+v", snapshot)
	}
	if snapshot.Skipped != 1 {
		t.Fatal("只统计元数据损坏的可见线程", snapshot.Skipped)
	}
	a, b, c := snapshot.Sessions[0], snapshot.Sessions[1], snapshot.Sessions[2]
	if a.ID != "thread" || a.Title != "" || !slices.Contains(a.Capabilities, "send") || a.UpdatedAt.Unix() != 1700000000 {
		t.Fatal("缺少当前提供方能力或泄露预览")
	}
	if b.Title != "其他提供方" || !slices.Equal(b.Capabilities, []string{"history"}) || !c.Busy || !slices.Equal(c.Capabilities, []string{"history"}) {
		t.Fatal("其他提供方和忙碌线程仅可读取")
	}
	calls := f.calls(t)
	probe := calls[5]["params"].(map[string]any)
	if probe["itemsView"] != "notLoaded" || probe["limit"] != float64(1) || probe["threadId"] != "thread" {
		t.Fatal("扫描只能探测一轮元数据")
	}
	for i, call := range calls[3:5] {
		args := call["params"].(map[string]any)
		providers, ok := args["modelProviders"].([]any)
		if !ok || len(providers) != 0 || i == 1 && args["cursor"] != "next" {
			t.Fatal("须显式请求所有提供方并沿游标翻页")
		}
	}
}

const (
	codexReadSteps   = "thread/list#active thread/read thread/turns/list thread/turns/list#older"
	codexSendSteps   = "thread/list#active thread/resume thread/turns/list thread/turns/list#older "
	codexCreateSteps = "thread/start turn/start thread/turns/list#saved"
)

func codexCompatibility(t *testing.T) {
	t.Helper()
	for _, version := range []string{"0.179.0", "0.181.0"} {
		f := newCodexCase(t, "", "initialize#"+version+" initialized config/read thread/list thread/list#next thread/turns/list#probe")
		snap, err := f.target.Adapter.Scan(t.Context(), f.target.CWD)
		if err != nil || len(snap.Sessions) != 3 || snap.Version != version {
			t.Fatalf("版本 %s 探测结果 %v", version, err)
		}
		if version == "0.179.0" && (!slices.Equal(snap.Capabilities, []string{"history"}) || len(snap.Sessions[1].Capabilities) != 0) {
			t.Fatal("较早协议版本只开放有原生分页标记的历史")
		}
		if version == "0.181.0" && !slices.Contains(snap.Capabilities, "send") {
			t.Fatal("兼容小版本不能要求逐个升级适配器")
		}
	}
	f := newCodexCase(t, "", "initialize initialized config/read#unknown thread/list thread/list#next thread/turns/list#probe")
	snap, err := f.target.Adapter.Scan(t.Context(), f.target.CWD)
	if err != nil || !slices.Equal(snap.Capabilities, []string{"history"}) {
		t.Fatal("无法确认当前提供方时保留可安全读取的历史")
	}
}

func codexHistory(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "history", codexReadSteps)
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "history done")
	m := f.events[0].Messages
	if len(m) != 2 || m[0].Text != "较早" || m[1].Text != "较新" || m[0].Role != "user" || m[1].Role != "assistant" || m[0].MessageID == m[1].MessageID {
		t.Fatalf("倒序历史或重复标识 %+v", m)
	}
	if m[0].CreatedAt.After(m[1].CreatedAt) || f.events[1].SessionID != f.task.SessionID {
		t.Fatal("顺序或绑定错误")
	}
	calls := f.calls(t)
	for _, call := range calls[5:] {
		p := call["params"].(map[string]any)
		if p["itemsView"] != "full" || p["threadId"] != "thread" {
			t.Fatal("历史请求范围错误")
		}
	}
}

func codexSend(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "send", codexSendSteps+"turn/start thread/turns/list#saved")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "history user "+strings.Repeat("delta ", 3)+"done")
	e := f.events
	if e[1].Text != f.task.Text || e[1].CreatedAt == nil || e[1].MessageID == "" || len(e[0].Messages) != 2 {
		t.Fatal("历史或本轮输入缺失")
	}
	if e[2].Text+e[3].Text+e[4].Text != "重连完成" || e[2].MessageID != e[4].MessageID || e[2].MessageID == e[1].MessageID {
		t.Fatal("混入其他线程或重复了已发送增量")
	}
	calls := f.calls(t)
	resume := calls[4]["params"].(map[string]any)
	turn := calls[7]["params"].(map[string]any)
	input := turn["input"].([]any)[0].(map[string]any)
	if resume["threadId"] != "thread" || turn["threadId"] != "thread" || input["text"] != f.task.Text || len(turn) != 2 {
		t.Fatal("不得更换线程或传递权限覆盖")
	}
}

func codexCreate(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "create", codexCreateSteps+" thread/name/set thread/read#renamed")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "bound user "+strings.Repeat("delta ", 3)+"done")
	id := native.SessionID("codex", f.task.WorkspaceID, "thread")
	if f.events[0].SessionID != id || f.events[5].SessionID != id || f.events[5].Title != "新名" {
		t.Fatal("创建后会话绑定错误")
	}
	calls := f.calls(t)
	params := calls[3]["params"].(map[string]any)
	if params["cwd"] != f.target.CWD || len(params) != 1 {
		t.Fatal("只可设置工作目录")
	}
}

func codexManage(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "rename", "thread/list#active thread/name/set thread/read#renamed")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "done")
	if f.events[0].Title != "新名" || f.calls(t)[4]["params"].(map[string]any)["name"] != "新名" {
		t.Fatal("未改名")
	}
	g := newCodexCase(t, "archive", "thread/list#active thread/archive thread/list#empty")
	if err := g.run(t, false); err != nil {
		t.Fatal(err)
	}
	g.check(t, "done")
	g.calls(t)
}

func codexStop(t *testing.T) {
	t.Helper()
	for _, kind := range []string{"approval", "permissions"} {
		f := newCodexCase(t, "send", codexSendSteps+"turn/start#"+kind+" reply turn/interrupt")
		if err := f.run(t, false); !errors.Is(err, native.ErrApprovalRequired) {
			t.Fatalf("审批应拒绝 %v", err)
		}
		f.check(t, "history user")
		calls := f.calls(t)
		reply := calls[len(calls)-2]
		result := reply["result"].(map[string]any)
		if kind == "approval" && (reply["id"] != "server" || result["decision"] != "cancel") {
			t.Fatal("未拒绝审批")
		}
		if kind == "permissions" && (reply["id"] != float64(18) || len(result["permissions"].(map[string]any)) != 0) {
			t.Fatal("授予了额外权限")
		}
	}
	f := newCodexCase(t, "send", codexSendSteps+"turn/start#cancel turn/interrupt")
	if err := f.run(t, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("未响应停止 %v", err)
	}
	f.check(t, "history user delta")
	calls := f.calls(t)
	params := calls[len(calls)-1]["params"].(map[string]any)
	if params["threadId"] != "thread" || params["turnId"] != "current" {
		t.Fatal("未中断本轮")
	}
}

func codexFailure(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		action, script, events string
		want                   error
	}{
		{"history", "thread/list#empty", "", native.ErrTargetChanged},
		{"create", "thread/start#noCWD", "", native.ErrTargetChanged},
		{"send", "thread/list#busy", "", native.ErrBusy},
		{"send", "thread/list#active thread/resume#moved", "", native.ErrTargetChanged},
		{"send", "thread/list#active thread/resume#other", "", native.ErrUnsupported},
		{"history", "thread/list#active thread/read thread/turns/list#unknown", "", native.ErrUnsupported},
		{"send", codexSendSteps + "turn/start#fail", "history user", native.ErrNative},
		{"create", "thread/start turn/start thread/turns/list#unsaved", "bound user " + strings.TrimSpace(strings.Repeat("delta ", 3)), native.ErrNative},
		{"create", "thread/start turn/start thread/turns/list#empty", "bound user " + strings.TrimSpace(strings.Repeat("delta ", 3)), native.ErrNative},
		{"rename", "thread/list#active thread/name/set thread/read", "", native.ErrNative},
		{"archive", "thread/list#active thread/archive thread/list#active", "", native.ErrNative},
	} {
		f := newCodexCase(t, tc.action, tc.script)
		if err := f.run(t, false); !errors.Is(err, tc.want) {
			t.Fatalf("%s 结果 %v 预期 %v", tc.script, err, tc.want)
		}
		f.check(t, tc.events)
		f.calls(t)
	}
}

func codexCallback(t *testing.T) {
	t.Helper()
	for _, replacement := range []bool{false, true} {
		f := newCodexCase(t, "send", codexSendSteps)
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		err := f.target.Adapter.Run(ctx, f.target, f.task, func(e wire.Event) error {
			if e.Type != "user" {
				return nil
			}
			if !replacement {
				return io.ErrClosedPipe
			}
			return os.Rename(f.target.CWD, filepath.Join(f.root, "moved"))
		})
		cancel()
		if replacement && !errors.Is(err, native.ErrTargetChanged) {
			t.Fatalf("写入前须再次复核目录 %v", err)
		}
		if !replacement && !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("回调错误未返回 %v", err)
		}
		f.calls(t)
	}
}

func nativeHistory(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "history", "")
	messages := make([]wire.Message, 0, 54)
	for i := range 53 {
		messages = append(messages, wire.Message{MessageID: strconv.Itoa(i), Text: "一样", Role: "user", CreatedAt: time.Unix(int64(i), 0)})
	}
	page, err := native.History(f.task, "branch", messages)
	if err != nil || len(page.Messages) != 50 || page.Before == nil {
		t.Fatalf("分页 %v", err)
	}
	messages = append(messages, wire.Message{MessageID: "new", Text: "新增", Role: "user", CreatedAt: time.Unix(55, 0)})
	f.task.Before = *page.Before
	prev, err := native.History(f.task, "branch", messages)
	if err != nil || len(prev.Messages) != 3 || prev.Before != nil || prev.Messages[2].CreatedAt.Unix() != 2 {
		t.Fatalf("追加后分页 %v", err)
	}
	if _, err := native.History(f.task, "other", messages); !errors.Is(err, native.ErrHistoryChanged) {
		t.Fatal("跨分支复用游标")
	}
	f.task.MachineID = strings.Repeat("b", 64)
	if _, err := native.History(f.task, "branch", messages); !errors.Is(err, native.ErrHistoryChanged) {
		t.Fatal("跨设备复用游标")
	}
	f.task.Before = ""
	disabled, err := native.History(f.task, "", messages)
	if err != nil || disabled.Before != nil {
		t.Fatal("无稳定分支应停用翻页")
	}
	long := strings.Repeat("中\n\x01", 49000)
	messages[len(messages)-1].Text = long
	page, err = native.History(f.task, "branch", messages)
	if err != nil || len(page.Messages) != 1 || page.Before == nil {
		t.Fatalf("长历史无法分页 %v", err)
	}
	page.Seq = math.MaxInt64
	raw, err := sonic.Marshal(page)
	if err != nil || len(raw) < 120*1024 || len(raw) > 128*1024 || !utf8.Valid(raw) || !strings.Contains(page.Messages[0].Text, "截断") {
		t.Fatal("历史字节或截断标记不符")
	}
	var out strings.Builder
	err = native.EmitDelta("message", long, func(e wire.Event) error {
		if !utf8.ValidString(e.Text) || e.MessageID != "message" || len(e.Text) > 40*1024 {
			t.Fatal("输出未在 UTF-8 边界切分")
		}
		out.WriteString(e.Text)
		return nil
	})
	if err != nil || out.String() != long {
		t.Fatal("长增量有损")
	}
}

func nativeProcesses(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "worker")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nsleep 30 &\necho ready\nwait\n"), 0o700); err != nil { //nolint:gosec // 临时测试进程需要执行位。
		t.Fatal(err)
	}
	if _, _, _, err := native.Start(t.Context(), "worker", dir, nil); err == nil {
		t.Fatal("不接受相对程序")
	}
	for _, stop := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		cmd, stdin, stdout, err := native.Start(ctx, binary, dir, nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if !bufio.NewScanner(stdout).Scan() {
			cancel()
			t.Fatal("未启动进程组")
		}
		fd, err := syscall.Dup(int(stdout.(*os.File).Fd()))
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		pipe := os.NewFile(uintptr(fd), "owned")
		exited := make(chan error, 1)
		go func() { _, err := io.ReadAll(pipe); exited <- err }()
		if stop {
			cancel()
		} else {
			native.Close(cmd, stdin, stdout)
		}
		select {
		case err := <-exited:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("子进程仍持有管道")
		}
		if stop {
			native.Close(cmd, stdin, stdout)
		}
		cancel()
		if err := pipe.Close(); err != nil {
			t.Fatal(err)
		}
		if cmd.ProcessState == nil {
			t.Fatal("未 Wait 回收子进程")
		}
	}
}

func codexProbe(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "", "thread/list#active thread/turns/list#unknown")
	for range 2 {
		a := codex.New(f.target.Binary)
		snap, err := a.Scan(t.Context(), f.target.CWD)
		if err != nil || len(snap.Sessions) != 1 {
			t.Fatal("应保留独立能力", err)
		}
		if !slices.Equal(snap.Capabilities, []string{"rename", "archive"}) || !slices.Equal(snap.Sessions[0].Capabilities, snap.Capabilities) {
			t.Fatal("不支持原生分页仍开放历史、创建或续写")
		}
		f.calls(t)
	}
	empty := newCodexCase(t, "", "thread/list#empty thread/turns/list#invalid model/list#unsupported")
	snap, err := empty.target.Adapter.Scan(t.Context(), empty.target.CWD)
	if err != nil || !slices.Contains(snap.Capabilities, "create") {
		t.Fatal("空清单经无效线程探测后仍可新建", err)
	}
	empty.calls(t)
	broken := newCodexCase(t, "", "thread/list#broken")
	snap, err = broken.target.Adapter.Scan(t.Context(), broken.target.CWD)
	if err != nil || snap.Status != "degraded" || snap.Skipped != 1 || len(snap.Capabilities) != 0 {
		t.Fatal("全部线程损坏时不能发布空清单", err, snap.Status, snap.Skipped)
	}
}

func codexPersisted(t *testing.T) {
	t.Helper()
	for _, script := range []string{
		"persist thread/turns/list#withoutAssistant",
		"persist thread/turns/list#blocked",
		"persist thread/turns/list#noVisibleReply",
		"hidden thread/turns/list#saved",
	} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			f := newCodexCase(t, "send", codexSendSteps+"turn/start#"+script)
			if err := f.run(t, false); !errors.Is(err, native.ErrNative) {
				t.Fatalf("没有可见的本轮原生回复不能成功 %v", err)
			}
			f.check(t, "history user")
			f.calls(t)
		})
	}
	for _, kind := range []string{"withoutAssistant", "wrongAssistant", "blocked"} {
		f := newCodexCase(t, "send", codexSendSteps+"turn/start thread/turns/list#"+kind)
		if err := f.run(t, false); !errors.Is(err, native.ErrNative) {
			t.Fatalf("持久回读 %s 不一致不应成功 %v", kind, err)
		}
		f.check(t, "history user "+strings.TrimSpace(strings.Repeat("delta ", 3)))
		if f.events[4].Text != "完成" {
			t.Fatal("不应补发隐藏消息")
		}
	}
}

func codexHiddenHistory(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "history", "thread/list#active thread/read thread/turns/list#moderation")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "history done")
	m := f.events[0].Messages
	if len(m) != 2 || m[1].Text != "保留" {
		t.Fatal("不得展示隐藏、拦截或未知展示方式的内容")
	}
}

func codexHiddenOutput(t *testing.T) {
	t.Helper()
	for _, kind := range []string{"direct", "hidden", "unknown", "persist"} {
		f := newCodexCase(t, "send", codexSendSteps+"turn/start#"+kind+" thread/turns/list#moderation")
		if err := f.run(t, false); err != nil {
			t.Fatal(kind, err)
		}
		f.check(t, "history user delta done")
		if f.events[2].Text != "保留" {
			t.Fatal("只可发送已确认可见的助手回复")
		}
	}
	for _, kind := range []string{"late turn/interrupt", "summary"} {
		f := newCodexCase(t, "send", codexSendSteps+"turn/start#"+kind)
		if err := f.run(t, false); !errors.Is(err, native.ErrNative) {
			t.Fatal("已发出增量后发现被隐藏必须失败", kind, err)
		}
		f.check(t, "history user delta")
		f.calls(t)
	}
}

func codexBlocked(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "send", "thread/list#active thread/resume thread/turns/list#stall")
	f.events = runBlocked(t, f.target, f.task)
	f.check(t, "history user")
	f.calls(t)
}

func runBlocked(t *testing.T, target native.Target, task wire.TaskInput) []wire.Event {
	t.Helper()
	// 转义后约 240 KiB，能写满管道且不超出 user 事件的编码预算。
	task.Text = "x" + strings.Repeat("\x01", 40<<10)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	// user 紧挨 turn/start 或 prompt，计时不含子进程冷启动和历史读取。
	events := []wire.Event{}
	var timer *time.Timer
	err := target.Adapter.Run(ctx, target, task, func(e wire.Event) error {
		events = append(events, e)
		if e.Type == "user" && timer == nil {
			timer = time.AfterFunc(9*time.Second, cancel)
		}
		return nil
	})
	if timer == nil || !timer.Stop() {
		t.Fatalf("未进入写入阶段或写入保护未及时生效 %v", err)
	}
	if ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("写入未在父任务超时前返回 %v", err)
	}
	return events
}
