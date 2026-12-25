package agent_test

import (
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

const (
	codexModelPages = "model/list model/list#next "
	codexModelScan  = "thread/list#active thread/turns/list#probe "
)

func TestCodexModelsAndParts(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]func(*testing.T){
		"跨页目录与本机绑定": codexModels,
		"缺失或不完整的目录": codexMissingModels,
		"新建和继续复用选择": codexSelected,
		"目标进程撤回选择":  codexWithdrawn,
		"实时与历史投影":   codexProjection,
		"仅摘要或工具":    codexNonText,
		"失败改派与中断":   codexPartFailure,
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); test(t) })
	}
}

func codexModels(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "", codexModelScan+codexModelPages)
	snap, err := f.target.Adapter.Scan(t.Context(), f.target.CWD)
	if err != nil || !snap.ModelSelection || len(snap.Models) != 3 || len(snap.Sessions) != 1 {
		t.Fatalf("目录未完整加载 %v %+v", err, snap)
	}
	a, b, c := snap.Models[0], snap.Models[1], snap.Models[2]
	if !a.Option.IsDefault || a.Option.DefaultEffort != "low" || snap.Sessions[0].ModelKey != "" || snap.Sessions[0].Effort != "" {
		t.Fatal("不能把默认设置推断为会话选择")
	}
	if b.ID != "native-b" || b.Option.Name != "可选 B" || b.Provider != "local" || b.Option.Provider != "local" ||
		b.Option.Key != native.ModelKey("codex", "local", "native-b") || b.Option.DefaultEffort != "medium" ||
		!slices.Equal(b.Option.Efforts, []string{"minimal", "low", "medium", "high"}) {
		t.Fatal("模型调用标识、显示名、档位或提供方错误", b)
	}
	if c.Option.DefaultEffort != "" || c.Option.Efforts == nil || len(c.Option.Efforts) != 0 {
		t.Fatal("不能补出目录不存在的档位")
	}
	raw, err := sonic.MarshalString(snap.Models)
	if err != nil || strings.Contains(raw, "PRIVATE") || strings.Contains(raw, "native-b") || strings.Contains(raw, "list-b") {
		t.Fatal("泄露原生配置或句柄")
	}
	for i, call := range f.calls(t)[5:] {
		params := call["params"].(map[string]any)
		if params["includeHidden"] != false || i == 1 && params["cursor"] != "model-page" {
			t.Fatal("请求隐藏目录或未按原生游标翻页", params)
		}
	}
}

func codexMissingModels(t *testing.T) {
	t.Helper()
	for _, script := range []string{
		"model/list#unsupported", "model/list#close", "model/list#empty", "model/list#malformed", "model/list#failed",
		"model/list model/list#unsupported", "model/list model/list#duplicate", "model/list model/list#loop",
		"model/list#invalid", "model/list#invalidUTF8", "model/list#overlong",
	} {
		f := newCodexCase(t, "", codexModelScan+script)
		snap, err := f.target.Adapter.Scan(t.Context(), f.target.CWD)
		legacy := script == "model/list#unsupported"
		if err != nil || snap.ModelSelection == legacy || len(snap.Models) != 0 || len(snap.Sessions) != 1 ||
			!slices.Contains(snap.Capabilities, "history") || legacy && !slices.Contains(snap.Capabilities, "send") {
			t.Fatalf("未区分旧版、不完整与显式空目录 %s: %v %+v", script, err, snap)
		}
		f.calls(t)
	}
}

func (f *codexCase) choose(effort string) {
	f.task.ModelKey = native.ModelKey("codex", "local", "native-b")
	f.task.Effort, f.target.Effort = effort, effort
	f.target.Model = &native.Model{ID: "native-b", Provider: "local", Option: wire.ModelOption{
		Key: f.task.ModelKey, Name: "可选 B", Efforts: []string{"low", "medium", "high"},
	}}
}

func codexSelected(t *testing.T) {
	t.Helper()
	for _, tc := range []struct{ action, steps, effort string }{
		{"create", "thread/start ", ""},
		{"send", codexSendSteps, "high"},
	} {
		f := newCodexCase(t, tc.action, tc.steps+codexModelPages+"turn/start thread/turns/list#saved")
		f.task.Title = ""
		f.choose(tc.effort)
		if err := f.run(t, false); err != nil {
			t.Fatal(tc.action, err)
		}
		calls := f.calls(t)
		p := calls[len(calls)-2]["params"].(map[string]any)
		want := map[string]any{"threadId": "thread", "model": "native-b", "input": []any{
			map[string]any{"type": "text", "text": "提交原文", "text_elements": []any{}},
		}}
		if tc.effort != "" {
			want["effort"] = tc.effort
			f.check(t, "history user "+strings.Repeat("part ", 3)+"done")
			if calls[4]["params"].(map[string]any)["threadId"] != "thread" {
				t.Fatal("未复用线程")
			}
		} else {
			f.check(t, "bound user "+strings.Repeat("part ", 3)+"done")
		}
		if !reflect.DeepEqual(p, want) || f.events[5].SessionID != native.SessionID("codex", f.task.WorkspaceID, "thread") {
			t.Fatal("不允许更换线程或覆盖其他设置", p)
		}
	}
	f := newCodexCase(t, "send", codexSendSteps+"turn/start thread/turns/list#saved")
	f.task.FollowNative = true
	if err := f.run(t, false); err != nil || len(f.calls(t)[7]["params"].(map[string]any)) != 2 {
		t.Fatal("跟随本机不能下发模型或档位", err)
	}
}

func codexWithdrawn(t *testing.T) {
	t.Helper()
	for _, script := range []string{
		"model/list#hidden", "model/list#unsupported", "model/list#effort", "model/list#empty", "model/list#failed",
		"model/list model/list#duplicate", "model/list model/list#failed", "model/list#close",
	} {
		f := newCodexCase(t, "send", codexSendSteps+script)
		f.choose("high")
		if err := f.run(t, false); !errors.Is(err, native.ErrTargetChanged) {
			t.Fatalf("排队后目标失效 %s: %v", script, err)
		}
		f.calls(t) // 不得交付提示词。
	}
}

func codexProjection(t *testing.T) {
	t.Helper()
	steps := "thread/list#active thread/resume thread/turns/list#parts "
	f := newCodexCase(t, "send", steps+codexModelPages+"turn/start#parts thread/turns/list#parts")
	f.choose("high")
	var routes []string
	f.target.RecordRoutedModel = func(name string) { routes = append(routes, name) }
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	calls := f.calls(t)
	if !slices.Equal(routes, []string{"old-route", "实际 C"}) || calls[len(calls)-2]["params"].(map[string]any)["model"] != "native-b" {
		t.Fatal("改派不得重发、替换偏好或记录其他线程和轮次", routes)
	}
	raw, err := sonic.MarshalString(f.events)
	if err != nil || strings.Contains(raw, "PRIVATE") || strings.Contains(raw, f.target.CWD) {
		t.Fatal("公开事件含隐藏字段、跨轮内容、秘密或工作区绝对路径", err)
	}
	history := f.events[0].Messages
	if len(history) != 2 || history[0].Text != "提交原文" || history[1].Role != "assistant" || len(history[1].Parts) != 12 {
		t.Fatal("历史没有按原生轮次聚合有序可见块", raw)
	}
	checkCodexParts(t, history[1].Parts)
	if f.events[len(f.events)-1].RoutedModel != "实际 C" {
		t.Error("终态应携带最后确认的安全改派名")
	}
	if f.events[1].Type != "user" || f.events[len(f.events)-1].Type != "done" {
		t.Fatal("用户事件或终态错误")
	}
	live := codexLiveParts(t, f.events[2:len(f.events)-1])
	checkCodexParts(t, live)
	if live[0].ID == history[1].Parts[0].ID {
		t.Fatal("历史和本次任务的命名空间未隔离")
	}
}

func codexLiveParts(t *testing.T, events []wire.Event) []wire.Part {
	t.Helper()
	index := map[string]int{}
	parts := []wire.Part{}
	for _, e := range events {
		if e.Part == nil || e.Type != "part" || e.MessageID != events[0].MessageID || !wire.ValidID(e.MessageID) {
			t.Fatal("同一轮助手块标识错误", e)
		}
		p := *e.Part
		i, seen := index[p.ID]
		if !seen {
			if p.Type == "tool" && (p.Phase != "started" || p.Output != nil) {
				t.Fatal("工具未声明即返回结果", p)
			}
			index[p.ID] = len(parts)
			parts = append(parts, p)
			continue
		}
		if e.Op == "append" && p.Type == "text" {
			parts[i].Text += p.Text
			continue
		}
		if e.Op != "put" || parts[i].Phase != "started" || p.CallID != parts[i].CallID || p.Name != parts[i].Name {
			t.Fatal("重复完成、身份错误或更新方式错误", p)
		}
		parts[i] = p
	}
	return parts
}

func checkCodexParts(t *testing.T, parts []wire.Part) {
	t.Helper()
	if len(parts) != 12 || parts[0].Text != "前文" || parts[11].Text != "后文" ||
		!parts[1].Summary || !parts[2].Summary || parts[1].Text != "第一段" || parts[2].Text != "第二段" {
		t.Fatalf("正文、思考分段顺序或数量错误 %+v", parts)
	}
	ids := map[string]bool{}
	for i, want := range []struct{ name, phase, input, output string }{
		{"commandExecution", "finished", "echo first", "first result"},
		{"commandExecution", "failed", "echo second", "second result"},
		{"lookup", "finished", "safe term", "found"},
		{"fileChange", "finished", "src/a.go", "visible diff"},
		{"read", "failed", "safe file", "dynamic result"},
		{"webSearch", "finished", "query term", ""},
		{"spawnAgent", "finished", "", ""},
		{"imageView", "finished", "photo.png", ""},
	} {
		p := parts[i+3]
		if p.Type != "tool" || !wire.ValidID(p.CallID) || ids[p.CallID] || p.Name != want.name || p.Phase != want.phase {
			t.Fatal("身份、顺序或阶段错误", i, p)
		}
		ids[p.CallID] = true
		if want.input != "" && (p.Input == nil || !strings.Contains(*p.Input, want.input)) ||
			want.output != "" && (p.Output == nil || !strings.Contains(*p.Output, want.output)) ||
			want.output == "" && p.Output != nil {
			t.Fatal("工具输入或结果错配", i, p)
		}
	}
	if !parts[3].Redacted || !parts[5].Redacted || !strings.Contains(*parts[6].Input, "update") ||
		!strings.Contains(*parts[8].Input, "openPage") || parts[9].Input != nil || *parts[10].Input != "photo.png" {
		t.Fatal("工具展示字段或脱敏标记不符")
	}
}

func codexNonText(t *testing.T) {
	t.Helper()
	for _, script := range []string{"summaryOnly thread/turns/list#summaryOnly", "persist thread/turns/list#toolOnly"} {
		f := newCodexCase(t, "send", codexSendSteps+"turn/start#"+script)
		if err := f.run(t, false); err != nil {
			t.Fatal("没有正文的可见回复也应成功", err)
		}
		f.check(t, "history user part done")
		p := f.events[2].Part
		if p == nil || f.events[2].Op != "put" || strings.Contains(p.Text, "PRIVATE") ||
			p.Type == "reasoning" && (!p.Summary || !strings.Contains(p.Text, "[REDACTED]")) {
			t.Fatal("仅公开完整清洗后的摘要或工具", p)
		}
		f.calls(t)
	}
}

func TestCodexModelsAndPartsToolInputs(t *testing.T) {
	t.Parallel()
	f := newCodexCase(t, "send", "thread/list#active thread/resume thread/turns/list#toolInputs turn/start#toolInputs thread/turns/list#toolInputs")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.calls(t)
	raw, err := sonic.MarshalString(f.events)
	if err != nil || strings.Contains(raw, "PRIVATE") {
		t.Error("工具的隐藏内容、配置、环境或跨片凭据被上传", err)
	}
	if len(f.events) != 11 || len(f.events[0].Messages) != 2 {
		t.Fatal("工具重复或遗漏")
	}
	live := []wire.Part{*f.events[3].Part, *f.events[5].Part, *f.events[7].Part, *f.events[8].Part, *f.events[9].Part}
	for _, parts := range [][]wire.Part{live, f.events[0].Messages[1].Parts} {
		if len(parts) != 5 || parts[0].Input == nil || !strings.Contains(*parts[0].Input, "note") ||
			parts[0].Phase != "failed" || parts[0].Output == nil || *parts[0].Output != "visible error" {
			t.Error("MCP 开始帧参数、失败状态或文本结果未保留")
		}
		if parts[1].Input == nil || !strings.Contains(*parts[1].Input, "visible") ||
			parts[2].Output == nil || !strings.Contains(*parts[2].Output, "public [REDACTED]") {
			t.Error("工具合法参数或安全命令输出缺失")
		}
		if parts[3].Output == nil || *parts[3].Output != "visible text" || parts[4].Phase != "started" {
			t.Error("不得丢失可见搜索结果或将未完成工具判成功")
		}
	}
}

func TestCodexDetailBoundaries(t *testing.T) {
	t.Parallel()
	f := newCodexCase(t, "history", "thread/list#active thread/read thread/turns/list#safeDetails")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.check(t, "history done")
	raw, err := sonic.MarshalString(f.events)
	if err != nil || strings.Contains(raw, "PRIVATE") || strings.Contains(raw, f.target.CWD) || strings.Contains(raw, "private.txt") {
		t.Error("公开记录残留跨段凭据、隐藏文件、图片或绝对路径", err)
	}
	if !strings.Contains(raw, "public_name") {
		t.Error("具有可确认名称和状态的未知工具应只保留名称和状态")
	}
	if !strings.Contains(raw, "ordinary.jpg") || !strings.Contains(raw, "normal.txt") || strings.Count(raw, "visible") != 2 {
		t.Fatal("合法文件名、差异或文本丢失")
	}
}

func TestCodexModelProvider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ action, script string }{
		{"create", "thread/start#foreign"},
		{"send", "thread/list#active thread/resume#other"},
		{"send", codexSendSteps + "model/list#foreign"},
	} {
		f := newCodexCase(t, tc.action, tc.script)
		f.choose("high")
		if err := f.run(t, false); !errors.Is(err, native.ErrTargetChanged) {
			t.Fatal("提供方变化后不得交付提示词", tc.script, err)
		}
		f.calls(t)
	}
}

func TestCodexProtectedToolOutput(t *testing.T) {
	t.Parallel()
	steps := "thread/list#active thread/resume thread/turns/list#protected "
	f := newCodexCase(t, "send", steps+"turn/start#protected thread/turns/list#protected")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.calls(t)
	if len(f.events[0].Messages) != 2 {
		t.Fatal("缺少历史助手回复")
	}
	live := codexLiveParts(t, f.events[2:len(f.events)-1])
	for _, parts := range [][]wire.Part{f.events[0].Messages[1].Parts, live} {
		if len(parts) != 6 {
			t.Fatal("应保留所有工具状态", len(parts))
		}
		for _, p := range parts[:3] {
			if !p.Redacted || p.Output == nil || !strings.Contains(*p.Output, "[REDACTED]") {
				t.Error("MCP 或动态工具的跨块凭据未脱敏", p.Name)
			}
		}
		if parts[3].Output == nil || *parts[3].Output != "line one\nline two" {
			t.Error("安全文本仍应按换行分段")
		}
		for _, p := range parts[4:] {
			if p.Output != nil || p.Input == nil || p.Phase != "finished" || !p.Redacted {
				t.Error("二进制命令结果应省略而不影响安全输入和状态")
			}
		}
	}
	raw, err := sonic.MarshalString(f.events)
	if err != nil || strings.Contains(raw, "PRIVATE_") || strings.Contains(raw, "QUJDRA==") {
		t.Fatal("历史或实时帧泄露跨块凭据或图片", err)
	}
}

func TestCodexJoinedDetails(t *testing.T) {
	t.Parallel()
	steps := "thread/list#active thread/resume thread/turns/list#joined "
	f := newCodexCase(t, "send", steps+"turn/start#joined thread/turns/list#joined")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.calls(t)
	if len(f.events[0].Messages) != 2 {
		t.Fatal("缺少完整的历史回复")
	}
	live := codexLiveParts(t, f.events[2:len(f.events)-1])
	for _, parts := range [][]wire.Part{f.events[0].Messages[1].Parts, live} {
		if len(parts) < 6 {
			t.Fatal("工具或公开摘要被吞掉")
		}
		for _, p := range parts[:3] {
			if !p.Redacted || p.Output == nil || !strings.Contains(*p.Output, "[REDACTED]") {
				t.Error("标识前有其他字母的多段凭据未拦截", p.Name)
			}
		}
		for _, p := range parts[3:5] {
			if p.Output != nil || !p.Redacted || p.Input == nil || p.Phase != "finished" {
				t.Error("ANSI 规范化后的二进制结果未省略", p.Name)
			}
		}
		if len(parts) != 6 || !parts[5].Summary || !strings.Contains(parts[5].Text, "[REDACTED]") {
			t.Error("未对多段公开摘要做整体检测")
		}
	}
	raw, err := sonic.MarshalString(f.events)
	if err != nil || strings.Contains(raw, "PRIVATE_") || strings.Contains(raw, "QUJDRA==") {
		t.Fatal("中间或最终事件泄露凭据或图片", err)
	}
}

func TestCodexUnsafeDetails(t *testing.T) {
	t.Parallel()
	steps := "thread/list#active thread/resume thread/turns/list#unsafe "
	f := newCodexCase(t, "send", steps+"turn/start#unsafe thread/turns/list#unsafe")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.calls(t)
	for n, event := range f.events {
		raw, err := sonic.MarshalString(event)
		if err != nil || strings.Contains(raw, "PRIVATE_") || strings.Contains(raw, "QUJDRA==") {
			t.Errorf("第 %d 帧包含不应公开的详情", n)
		}
	}
	live := codexLiveParts(t, f.events[2:len(f.events)-1])
	for _, parts := range [][]wire.Part{f.events[0].Messages[1].Parts, live} {
		if len(parts) != 6 || !parts[0].Redacted || parts[0].Output == nil || *parts[0].Output != "clean" ||
			!parts[1].Summary || !parts[2].Summary || !parts[3].Redacted || parts[3].Output == nil ||
			*parts[3].Output != "safe" || parts[3].Input == nil || !strings.Contains(*parts[3].Input, "keep") ||
			!parts[4].Redacted || !parts[5].Redacted {
			t.Fatal("应保留安全前缀、相邻参数和工具状态，截断隐藏块及后续尾片")
		}
		var args map[string]sonic.NoCopyRawMessage
		if err := sonic.UnmarshalString(*parts[3].Input, &args); err != nil {
			t.Fatal(err)
		}
		if len(args) != 2 || string(args["mixed"]) != `["visible",{"count":2},true,null,"ok"]` {
			t.Error("只应移除含分段图片、凭据或内部字段的参数，安全混合数组应保持原结构")
		}
	}
}

func TestCodexSafeBlocks(t *testing.T) {
	t.Parallel()
	for i, blocks := range [][]string{
		{"data:image/png;\x1b[31mbase64,PRIVATE_IMAGE\x1b[0m"},
		{"report", "-", "ualice:PRIVATE_CANARY"},
		{"report", "Be\x1b[31ma", "rer PRIVATE_AUTH"},
	} {
		if text, hidden, _ := native.SafeDetailBlocks(blocks); !hidden || strings.Contains(text, "PRIVATE_") {
			t.Errorf("第 %d 组公开块未完整筛除敏感内容", i)
		}
	}
	text, hidden, cut := native.SafeDetailBlocks([]string{"git status -uno", "clean"})
	if text != "git status -uno\nclean" || hidden || cut {
		t.Fatal("安全内容不应误删或丢失分段")
	}
}

func TestCodexPersistedCommand(t *testing.T) {
	t.Parallel()
	f := newCodexCase(t, "send", codexSendSteps+"turn/start#prefix thread/turns/list#prefix")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	f.calls(t)
	var calls []string
	results := map[string]string{}
	for _, event := range f.events[2 : len(f.events)-1] {
		p := event.Part
		if p == nil || p.Type != "tool" || event.Op != "put" || event.MessageID != f.events[2].MessageID {
			t.Fatal("命令回读只能以原消息的工具快照更新")
		}
		if p.Phase == "started" {
			calls = append(calls, p.CallID)
			continue
		}
		if p.Output != nil {
			if _, exists := results[p.CallID]; exists || p.Input == nil || p.Phase != "finished" {
				t.Fatal("不得重复发送命令结果、丢失输入或发送未确认的增量前缀")
			}
			results[p.CallID] = *p.Output
		}
	}
	if len(calls) != 2 || len(results) != 2 || results[calls[0]] != "AB" || results[calls[1]] != "public [REDACTED]" {
		t.Fatal("增量代替了完整结果，或回读结果未正确脱敏")
	}
}

func TestCodexMixedReplay(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"default", "selected", "follow"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			steps := "thread/list#active thread/resume thread/turns/list#mixed "
			if mode == "selected" {
				steps += codexModelPages
			}
			f := newCodexCase(t, "send", steps+"turn/start#mixed thread/turns/list#mixed")
			if mode == "selected" {
				f.choose("high")
			}
			f.task.FollowNative = mode == "follow"
			if err := f.run(t, false); err != nil {
				t.Fatal(err)
			}
			f.calls(t)
			if len(f.events[0].Messages) != 2 || len(f.events[0].Messages[1].Parts) != 4 {
				t.Fatal("历史应将交错条目合并为同一助手消息")
			}
			checkCodexMixed(t, f.events[2:len(f.events)-1], mode == "default")
		})
	}
}

func checkCodexMixed(t *testing.T, events []wire.Event, legacy bool) {
	t.Helper()
	if len(events) < 7 {
		t.Fatal("交错正文或工具块缺失", len(events))
	}
	id := events[0].MessageID
	for _, e := range events {
		if !wire.ValidID(id) || e.MessageID != id {
			t.Error("同一轮中途更换消息 ID")
			break
		}
	}
	first := id
	if legacy {
		if events[0].Type != "delta" || events[0].Text != "前" {
			t.Fatal("旧默认路径应保留首段 delta")
		}
	} else {
		if events[0].Part == nil || events[0].Part.Text != "前" {
			t.Fatal("显式和跟随本机应从 part 开始")
		}
		first = events[0].Part.ID
	}
	if p := events[2].Part; p == nil || p.ID != first || events[2].Op != "append" || p.Text != "文" {
		t.Error("工具之后到达的同一正文后缀没有归回原块")
	}
	if p := events[4].Part; p == nil || p.ID == first || p.Text != "后文" {
		t.Error("第二段正文没有独立块")
	}
	if len(events) != 8 {
		t.Fatalf("缺少补齐帧或重复发送工具结果，共 %d 帧", len(events))
	}
	start, end, saved := events[1].Part, events[3].Part, events[7].Part
	if start == nil || end == nil || saved == nil || start.Phase != "started" || end.Output != nil ||
		end.Phase != "finished" || saved.Phase != end.Phase || events[7].Op != "put" ||
		start.ID != end.ID || end.ID != saved.ID || start.CallID != end.CallID || end.CallID != saved.CallID {
		t.Fatal("补齐必须用原工具身份和状态全量替换")
	}
	if saved.Input == nil || *saved.Input != "show first" || saved.Output == nil ||
		*saved.Output != "补齐结果 [REDACTED]" || !saved.Redacted {
		t.Fatal("补齐遗漏输入、可见输出或脱敏标记")
	}
	if p := events[6].Part; p == nil || p.CallID == saved.CallID || p.Output == nil || *p.Output != "已有结果" {
		t.Fatal("同名工具的已有结果不应被覆盖或重发")
	}
}

func codexPartFailure(t *testing.T) {
	t.Helper()
	f := newCodexCase(t, "send", codexSendSteps+codexModelPages+"turn/start#routeFailure")
	f.choose("high")
	var route string
	f.target.RecordRoutedModel = func(name string) { route = name }
	if err := f.run(t, false); !errors.Is(err, native.ErrNative) || route != "实际 C" {
		t.Fatal("失败时也要回送已确认的改派", err, route)
	}
	f.check(t, "history user")
	f.calls(t)
	g := newCodexCase(t, "send", codexSendSteps+"turn/start#stopPart turn/interrupt")
	err := g.target.Adapter.Run(t.Context(), g.target, g.task, func(e wire.Event) error {
		if e.Type == "part" {
			return io.ErrClosedPipe
		}
		return nil
	})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("回调错误应中断当前轮", err)
	}
	g.calls(t)
}
