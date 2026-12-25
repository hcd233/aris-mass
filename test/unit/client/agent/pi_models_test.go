package agent_test

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

func TestPiModelsAndParts(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]func(*testing.T){
		"扫描与分支设置":   piModels,
		"明确不支持与坏表":  piEnumeration,
		"发送前撤回或钳制":  piRevalidate,
		"新建及设置读回":   piSettings,
		"倒序并行与分支回放": piOrderedParts,
		"工具轮和异常终态":  piToolTurns,
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); test(t) })
	}
}

func piModels(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "history", "model")
	entries := slices.Concat(f.lines["session"], f.lines["fork"], f.lines["meta"])
	f.replace(t, strings.Join(entries, "\n")+"\n")
	s := f.scan(t)
	if !s.ModelSelection || len(s.Models) != 4 || len(s.Sessions) != 1 {
		t.Fatal("Pi 未交付有效模型表", s.ModelSelection, len(s.Models))
	}
	if f.calls(t) != "get_state get_available_models get_available_thinking_levels" {
		t.Fatal("扫描只能核对当前模型，不能逐一切换", f.calls(t))
	}
	want := [][]string{
		{"off", "low", "high"}, {"off", "low", "medium", "high", "max"}, {},
		{"off", "minimal", "low", "medium", "high", "xhigh"},
	}
	for i, m := range s.Models {
		if !m.Valid("pi") || !slices.Equal(m.Option.Efforts, want[i]) || m.Option.IsDefault {
			t.Errorf("模型 %d 的可用档位错误: %+v", i, m.Option)
		}
	}
	first, second := s.Models[0], s.Models[1]
	if first.Option.Key == second.Option.Key || first.Provider != "stub" || second.Provider != "other" ||
		second.ID != "local" || second.Option.Name != "同名" || second.Option.Provider != "other" {
		t.Fatal("同名模型绑定错误")
	}
	if session := s.Sessions[0]; session.ModelKey != second.Option.Key || session.Effort != "high" {
		t.Fatal("没有从当前分支恢复选择", session.ModelKey, session.Effort)
	}
	if err := f.run(t, false); err != nil || len(f.events[0].Messages) != 2 {
		t.Fatal("会话设置、其他分支不应作为聊天出现", err)
	}
	piNoLeaks(t, f.events)
}

func TestPiFixedOff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ id, level, want string }{
		{id: "plain", level: "off"},
		{id: "plain", level: "high", want: "high"},
		{id: "local", level: "off", want: "off"},
		{id: "missing", level: "off", want: "off"},
	} {
		f := newPiCase(t, "send", "model")
		meta := strings.NewReplacer(`"local"`, `"`+tc.id+`"`, `"high"`, `"`+tc.level+`"`)
		records := strings.Join(f.lines["session"], "\n") + "\n" + meta.Replace(strings.Join(f.lines["meta"], "\n"))
		f.replace(t, records+"\n")
		s := f.scan(t)
		if len(s.Sessions) != 1 || s.Sessions[0].ModelKey != native.ModelKey("pi", "other", tc.id) ||
			s.Sessions[0].Effort != tc.want || !slices.Contains(s.Sessions[0].Capabilities, "send") {
			t.Errorf("%s/%s: 仅应去除已证实非推理模型的固定 off", tc.id, tc.level)
		}
	}
}

func piEnumeration(t *testing.T) {
	t.Helper()
	f := newPiCase(t, "send", "")
	if s := f.scan(t); s.ModelSelection || !slices.Contains(s.Capabilities, "send") || s.Sessions[0].ModelKey != "" {
		t.Fatal("明确不支持枚举应继续提供旧版默认，不得推测历史设置")
	}
	for _, mode := range []string{
		"noModels", "invalidModels", "duplicate", "modelError", "invalidSuccess",
		"disconnect", "contradiction", "invalidLevels", "mixedLevels",
	} {
		f = newPiCase(t, "send", mode)
		s := f.scan(t)
		if !s.ModelSelection || len(s.Models) != 0 || len(s.Sessions) != 1 || !slices.Contains(s.Capabilities, "history") {
			t.Errorf("%s 必须保留历史，不能降级到默认生成", mode)
		}
	}
}

func (f *piCase) selectModel(provider, level string) {
	option := wire.ModelOption{Key: native.ModelKey("pi", provider, "local"), Provider: provider, Name: "同名",
		Efforts: []string{"off", "low", "high"}}
	f.target.Model = &native.Model{Provider: provider, ID: "local", Option: option}
	f.target.Effort, f.task.ModelKey, f.task.Effort = level, option.Key, level
}

func piRevalidate(t *testing.T) {
	t.Helper()
	for _, mode := range []string{
		"clamp", "noLevel", "noModels", "otherModel", "invalidModels", "disconnect",
		"wrongMeta", "unrelated", "mixedLevels", "",
	} {
		f := newPiCase(t, "send", mode)
		f.selectModel("other", "high")
		f.target.RecordWrite = func(os.FileInfo) { t.Error("未确认的写入被采纳", mode) }
		err := f.run(t, false)
		if !errors.Is(err, native.ErrTargetChanged) || strings.Contains(f.calls(t), "prompt") {
			t.Errorf("%s: 目标变化后不得发送: %v %s", mode, err, f.calls(t))
		}
	}
}

func piSettings(t *testing.T) {
	t.Helper()
	for _, action := range []string{"create", "send"} {
		f := newPiCase(t, action, "model")
		f.selectModel("other", "high")
		want := "get_state get_available_models set_model get_available_thinking_levels set_thinking_level get_state prompt"
		var saved os.FileInfo
		if action == "create" {
			want += " set_session_name get_state"
		} else {
			f.target.RecordWrite = func(info os.FileInfo) { saved = info }
		}
		if err := f.run(t, false); err != nil || f.calls(t) != want {
			t.Fatalf("%s 没有按顺序设置并核对模型: %v %s", action, err, f.calls(t))
		}
		if action == "send" && (saved == nil || !os.SameFile(f.target.FileInfo, saved) || saved.Size() <= f.target.FileInfo.Size()) {
			t.Fatal("合法模型元数据或工具结果被误判成外部写入")
		}
	}
	f := newPiCase(t, "send", "model")
	f.selectModel("stub", "low")
	if err := f.run(t, false); err != nil || f.calls(t) != "get_state get_available_models get_available_thinking_levels get_state prompt" {
		t.Fatal("不应重复设置同一模型或档位", f.calls(t), err)
	}
}

func piNoLeaks(t *testing.T, events []wire.Event) {
	t.Helper()
	raw, err := sonic.Marshal(events)
	if err != nil || strings.Contains(string(raw), "FORBIDDEN") || strings.Contains(string(raw), "private-") {
		t.Fatal("发出了内部字段、原生调用标识、图片或跨片凭据", err)
	}
}

// 按消费端语义归并。旧 delta 的合成首块 ID 与消息 ID 相同。
func piMerge(t *testing.T, events []wire.Event) []wire.Part {
	t.Helper()
	parts := []wire.Part{}
	index := map[string]int{}
	for _, e := range events {
		if e.Type == "delta" {
			e.Part, e.Op = &wire.Part{Type: "text", ID: e.MessageID, Text: e.Text}, "append"
		}
		if e.Part == nil {
			continue
		}
		id := e.MessageID + ":" + e.Part.ID
		i, ok := index[id]
		if !ok {
			i = len(parts)
			index[id] = i
			parts = append(parts, *e.Part)
			continue
		}
		if e.Op == "append" {
			parts[i].Text += e.Part.Text
		} else if e.Op == "put" && parts[i].CallID == e.Part.CallID {
			parts[i] = *e.Part
		} else {
			t.Fatal("同一块的调用标识或更新操作不稳定")
		}
	}
	return parts
}

func piOrderedParts(t *testing.T) {
	t.Helper()
	var first []wire.Part
	for _, selection := range []string{"default", "explicit", "follow"} {
		f := newPiCase(t, "send", "model")
		if selection == "explicit" {
			f.selectModel("other", "high")
		} else {
			f.task.FollowNative = selection == "follow"
		}
		if err := f.run(t, false); err != nil {
			t.Fatal(selection, err)
		}
		if selection != "explicit" && strings.Contains(f.calls(t), "set_") {
			t.Fatal("默认模式下发了覆盖", f.calls(t))
		}
		piNoLeaks(t, f.events)
		parts := piMerge(t, f.events)
		if len(parts) != 7 || parts[0].Text != "前段" || parts[1].Type != "reasoning" || parts[1].Text != "公开" ||
			parts[3].Text != "中段" || parts[5].Text != "尾段" || parts[6].Text != "后续" {
			t.Fatal("公开块缺失、重复或次序错误", parts)
		}
		a, b := parts[2], parts[4]
		if a.CallID == "" || a.CallID == b.CallID || a.Name != "read" || b.Name != "read" ||
			a.Phase != "finished" || b.Phase != "failed" || a.Input == nil || b.Input == nil ||
			!strings.Contains(*a.Input, `"path":"a"`) || !strings.Contains(*b.Input, `"path":"b"`) ||
			a.Output == nil || *a.Output != "AB\n另行" || !b.Redacted {
			t.Fatal("同名工具倒序完成时丢失输入、结果或状态", parts)
		}
		if first != nil && !reflect.DeepEqual(first, parts) {
			t.Fatal("默认、显式和跟随模式的块 ID 或内容不一致")
		}
		first = parts
		piReplay(t, f)
	}
}

func piReplay(t *testing.T, f *piCase) {
	t.Helper()
	f.task.Action, f.task.Text, f.target.Capabilities = "history", "", []string{"history"}
	f.target.Model, f.task.ModelKey, f.task.Effort, f.target.Effort, f.task.FollowNative = nil, "", "", "", false
	var err error
	f.target.FileInfo, err = os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.run(t, false); err != nil {
		t.Fatal("不能读取落盘结果", err)
	}
	piNoLeaks(t, f.events)
	messages := f.events[0].Messages
	if len(messages) != 5 || len(messages[3].Parts) != 6 || messages[3].Parts[2].Output == nil ||
		*messages[3].Parts[2].Output != "AB\n另行" || messages[3].Parts[4].Phase != "failed" {
		t.Fatal("历史没有将同一分支的工具结果归回助手消息", messages)
	}
	if err := f.run(t, false); err != nil || !reflect.DeepEqual(messages, f.events[0].Messages) {
		t.Fatal("历史回放不稳定", err)
	}
}

func piToolTurns(t *testing.T) {
	t.Helper()
	for _, mode := range []string{"tool", "split", "intermediate", "wrongCall", "unsettled"} {
		f := newPiCase(t, "send", mode)
		err := f.run(t, false)
		piNoLeaks(t, f.events)
		if mode == "tool" || mode == "split" {
			parts := piMerge(t, f.events)
			if err != nil || len(parts) == 0 || parts[len(parts)-1].Phase != "finished" {
				t.Errorf("%s: 仅工具/思考的成功轮未正确完成: %v", mode, err)
			}
		} else if err == nil || slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" }) {
			t.Errorf("%s: 中间轮、断流或错误落盘不能成功", mode)
		}
	}
}

func TestPiDetailBoundaries(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "history", "")
	entries := slices.Concat(f.lines["session"], f.lines["boundaries"])
	f.replace(t, strings.Join(entries, "\n")+"\n")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	messages := f.events[0].Messages
	if len(messages) != 4 || len(messages[2].Parts) != 3 || len(messages[3].Parts) == 0 {
		t.Fatal("工具调用丢失或混入孤立结果")
	}
	for _, part := range slices.Concat(messages[2].Parts, messages[3].Parts) {
		if part.Input != nil && strings.Contains(*part.Input, "FORBIDDEN") {
			t.Error("嵌套参数或隐藏参数泄露")
		}
		if part.Output != nil && strings.Contains(*part.Output, "FORBIDDEN") {
			t.Error("分片后遗留了凭据、图片或内部 JSON")
		}
		if strings.Contains(part.Text, "FORBIDDEN") {
			t.Error("思考块残留内部字段")
		}
	}
	a := messages[2].Parts[0]
	b := messages[3].Parts[len(messages[3].Parts)-1]
	if a.CallID == b.CallID || a.Input == nil || !strings.Contains(*a.Input, "valid") || b.Output == nil || *b.Output != "good" {
		t.Fatal("不能因排除私有内容丢弃安全相邻参数或跨轮错配同名调用")
	}
}

func TestPiDelayedMetadata(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "send", "delayed")
	f.selectModel("other", "high")
	var saved os.FileInfo
	f.target.RecordWrite = func(info os.FileInfo) { saved = info }
	if err := f.run(t, false); err != nil || saved == nil {
		t.Fatal("随提示词落盘的已确认设置不应阻止后续操作", err)
	}
}

func TestPiToolDisclosure(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "send", "disclosure")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{true, false} {
		parts := piReviewParts(t, f, live)
		if len(parts) < 4 || parts[0].Phase != "failed" || parts[0].Input == nil ||
			!strings.Contains(*parts[0].Input, "limit") || parts[2].Output == nil || *parts[2].Output != "ok" {
			t.Fatal("正常结果、失败状态或可公开输入丢失")
		}
		data, err := sonic.Marshal(f.events)
		if err != nil || strings.Contains(string(data), "FORBIDDEN") || strings.Contains(string(data), "Received arguments") {
			t.Errorf("live=%v: 工具校验错误回显了内部参数", live)
		}
		if strings.Contains(string(data), "REVG") || strings.Contains(string(data), "QUJD") {
			t.Errorf("live=%v: 完整 data URI 标记后的图片分片泄露", live)
		}
	}
}

func piReviewParts(t *testing.T, f *piCase, live bool) []wire.Part {
	t.Helper()
	if live {
		return piMerge(t, f.events)
	}
	f.task.Action, f.task.Text, f.target.Capabilities = "history", "", []string{"history"}
	var err error
	f.target.FileInfo, err = os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.run(t, false); err != nil || len(f.events[0].Messages) < 4 {
		t.Fatal("无法回读工具结果", err)
	}
	return f.events[0].Messages[3].Parts
}

func TestPiToolReplacement(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "send", "replaced")
	if err := f.run(t, false); err != nil {
		t.Error("扩展替换工具结果后落盘核验失败", err)
	}
	for _, live := range []bool{true, false} {
		parts := piReviewParts(t, f, live)
		data, err := sonic.Marshal(f.events)
		if err != nil || strings.Contains(string(data), "FORBIDDEN") {
			t.Errorf("live=%v: 未经 message_end 确认的旧结果泄露", live)
		}
		if len(parts) < 6 {
			t.Fatal("工具调用丢失")
		}
		for i, want := range []string{"", "", "", "替换后", "回读后", ""} {
			p := parts[i]
			if p.Phase != "finished" || p.Input == nil {
				t.Errorf("live=%v: 工具 %d 状态或输入丢失", live, i)
			}
			if i == 1 || i == 2 {
				if p.Output != nil || !p.Redacted {
					t.Errorf("live=%v: 工具 %d 应完全遮蔽输出", live, i)
				}
			} else if p.Output == nil || *p.Output != want {
				t.Errorf("live=%v: 工具 %d 没有使用权威结果", live, i)
			}
		}
	}
}

func TestPiHiddenReadback(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "send", "staleResult")
	if err := f.run(t, false); err == nil {
		t.Error("落盘与权威遮蔽结果矛盾时不能成功")
	}
	piNoLeaks(t, f.events)
}

func piNoToolFill(t *testing.T, mode string, events []wire.Event) {
	t.Helper()
	for _, e := range events {
		if e.Part != nil && e.Part.Output != nil && *e.Part.Output == "回读后" {
			t.Errorf("%s: 回读冲突时补发了其他工具的输出", mode)
		}
	}
}

func TestPiMalformedStopReadback(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"badStopHidden", "badStopLate"} {
		f := newPiCase(t, "send", mode)
		f.target.RecordWrite = func(os.FileInfo) { t.Error("不能采纳冲突的快照") }
		err := f.run(t, false)
		done := slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" })
		if !errors.Is(err, native.ErrNative) || done {
			t.Errorf("%s: 回读矛盾时不能成功: %v", mode, err)
		}
		piNoToolFill(t, mode, f.events)
		piNoLeaks(t, f.events)
	}
}

func TestPiMalformedStopReplacement(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"badStopBoth", "badStopFile", "badStopCombined", "badStopShifted"} {
		f := newPiCase(t, "send", mode)
		f.target.RecordWrite = func(os.FileInfo) { t.Error("损坏记录不能证明完整写入") }
		err := f.run(t, false)
		piNoLeaks(t, f.events)
		done := slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" })
		if mode == "badStopBoth" {
			if err != nil || !done {
				t.Fatal(mode, err)
			}
		} else {
			if !errors.Is(err, native.ErrNative) || done {
				t.Fatal(mode, err)
			}
			piNoToolFill(t, mode, f.events)
		}
		var prior, cleared wire.Event
		for _, e := range f.events {
			if e.Part == nil || e.Part.Type != "tool" {
				continue
			}
			if e.Part.Output != nil && *e.Part.Output == "替换后" {
				prior = e
			} else if prior.Part != nil && e.MessageID == prior.MessageID && e.Part.ID == prior.Part.ID {
				cleared = e
			}
		}
		if prior.Part == nil || cleared.Part == nil || cleared.Op != "put" || cleared.Part.CallID != prior.Part.CallID ||
			cleared.Part.Output != nil || !cleared.Part.Redacted || cleared.Part.Phase == "finished" ||
			cleared.Part.Input == nil || !reflect.DeepEqual(prior.Part.Input, cleared.Part.Input) {
			t.Errorf("%s: 未用原块身份和安全输入替换已发布的结果", mode)
		}
		parts := piMerge(t, f.events)
		if len(parts) != 7 || parts[6].Text != "完成" || parts[3].Output != nil {
			t.Errorf("%s: 正常 stop 后仍展示旧值", mode)
		}
		if mode == "badStopBoth" && (parts[4].Output == nil || *parts[4].Output != "回读后") {
			t.Error("不能阻止同轮其他工具合法缺省补齐")
		}
		replay := piReviewParts(t, f, false)
		count, index := 6, 3
		if mode == "badStopShifted" {
			count, index = 5, 2 // 仅落盘时第一个工具已隐藏。
		}
		if len(replay) != count || replay[index].Output != nil || !replay[index].Redacted {
			t.Error("损坏结果的历史仍显示旧值")
		}
	}
}

func TestPiHiddenToolPhase(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "send", "badStopPhase")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{true, false} {
		parts := piReviewParts(t, f, live)
		piNoLeaks(t, f.events)
		if len(parts) < 6 || parts[1].Phase != "failed" || !parts[1].Redacted || parts[1].Output != nil ||
			parts[1].Input == nil || !strings.Contains(*parts[1].Input, `"f1"`) {
			t.Errorf("live=%v: 隐藏结果从成功改为失败时应保留输入，只更新状态", live)
		}
	}
}

// 复用带正常 stop 的替换场景；工具 1 被隐藏，工具 3 先完成后损坏，工具 4 合法省略结果。
func (s *piStub) badStop(t *testing.T) []string {
	t.Helper()
	lines := slices.Clone(s.frames["replaced"])
	saved := slices.Clone(s.frames["replacedSaved"])
	switch s.mode {
	case "badStopHidden", "badStopCombined":
		lines[18] = strings.Replace(lines[18], `[{"type":"text","text":"FORBIDDEN"}]`, `{}`, 1)
		saved[6] = strings.Replace(saved[6], `,"hidden":true`, "", 1)
	case "badStopLate":
		saved[8] = strings.Replace(saved[8], "完成", "不同的落盘正文", 1)
	case "badStopShifted":
		saved[1] = strings.Replace(saved[1], `"id":"private-0"`, `"id":"private-0","hidden":true`, 1)
	case "badStopPhase":
		// 隐藏成功、迟到的同一成功明文、隐藏失败；落盘保留两次隐藏结果。
		stale := strings.Replace(lines[18], `,"hidden":true`, "", 1)
		failure := strings.Replace(lines[18], `"isError":false`, `"isError":true`, 1)
		lines = slices.Insert(lines, 19, stale, failure)
		failure = strings.NewReplacer(
			`"v6"`, `"failed"`,
			`"v5"`, `"v6"`,
			`"isError":false`, `"isError":true`,
		).Replace(saved[6])
		saved[7] = strings.Replace(saved[7], `"v6"`, `"failed"`, 1)
		saved = slices.Insert(saved, 7, failure)
	}
	switch s.mode {
	case "badStopBoth", "badStopFile", "badStopCombined", "badStopShifted":
		const output = `[{"type":"text","text":"替换后"}]`
		if s.mode == "badStopBoth" {
			lines = slices.Insert(lines, 13, strings.Replace(lines[12], output, `{}`, 1))
		}
		broken := strings.NewReplacer(`"v4"`, `"broken"`, `"v3"`, `"v4"`, output, `{}`).Replace(saved[4])
		saved[5] = strings.Replace(saved[5], `"v4"`, `"broken"`, 1)
		saved = slices.Insert(saved, 5, broken)
	}
	piAppend(t, s.path, strings.ReplaceAll(strings.Join(saved, "\n"), "@parent", s.parent))
	return lines
}

func TestPiTerminatingTools(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"send", "create"} {
		f := newPiCase(t, action, "terminating")
		if err := f.run(t, false); err != nil || f.events[len(f.events)-1].Type != "done" {
			t.Errorf("%s: 全部工具确认终止并落盘后应成功: %v", action, err)
			continue
		}
		parts := piMerge(t, f.events)
		if len(parts) != 2 || parts[0].Output == nil || *parts[0].Output != "one" || parts[1].Output == nil || *parts[1].Output != "two" {
			t.Fatal("工具终态错配")
		}
	}
	for _, mode := range []string{"terminatingPartial", "terminatingUnsettled", "terminatingMissing", "terminatingBroken", "terminatingAbsent"} {
		f := newPiCase(t, "send", mode)
		if err := f.run(t, false); err == nil || slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" }) {
			t.Errorf("%s: 未完成的工具轮不能成功", mode)
		}
		if snap := f.scan(t); len(snap.Sessions) != 1 || !snap.Sessions[0].Busy {
			t.Errorf("%s: 无终态证据时不能解除写保护", mode)
		}
	}
}

func TestPiDelayedContradiction(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"send", "create"} {
		for _, mode := range []string{"delayedModel", "delayedLevel", "delayedFill"} {
			f := newPiCase(t, action, mode)
			f.selectModel("other", "high")
			f.target.RecordWrite = func(os.FileInfo) { t.Error("没有验证选择就接受了快照") }
			err := f.run(t, false)
			if mode == "delayedFill" {
				piNoToolFill(t, mode, f.events)
			}
			done := slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" })
			if !errors.Is(err, native.ErrTargetChanged) || done ||
				strings.Count(f.calls(t), "prompt") != 1 || strings.Contains(f.calls(t), "set_session_name") {
				t.Errorf("%s %s: 读回后延迟落盘的矛盾设置不能确认成功或重发: %v %s", action, mode, err, f.calls(t))
			}
		}
	}
}

func TestPiNormalizedDetails(t *testing.T) {
	t.Parallel()
	f := newPiCase(t, "send", "normalized")
	if err := f.run(t, false); err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{true, false} {
		parts := piReviewParts(t, f, live)
		data, err := sonic.Marshal(f.events)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"FORBIDDEN-ANSI", "REVG", "FORBIDDEN-IMG", "FORBIDDEN-JOIN", "FORBIDDEN-TAIL", "FORBIDDEN-OBJ"} {
			if strings.Contains(string(data), marker) {
				t.Errorf("live=%v: 归一化或移除隐藏块后仍输出 %s", live, marker)
			}
		}
		if len(parts) < 7 || parts[6].Output == nil || *parts[6].Output != "普通内容\n仍可读" {
			t.Fatal("漏掉正常多块工具结果")
		}
		for i, p := range parts[:6] {
			if p.Phase != "failed" || !p.Redacted || p.Input == nil {
				t.Errorf("live=%v: 工具 %d 未保留失败状态、输入及省略标记", live, i)
			}
		}
	}
}

func TestPiMalformedTool(t *testing.T) {
	t.Parallel()
	for i := range 6 {
		f := newPiCase(t, "send", "terminatingBad"+strconv.Itoa(i))
		err := f.run(t, false)
		rejected := errors.Is(err, native.ErrNative) || errors.Is(err, native.ErrBusy)
		if !rejected || slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" }) {
			t.Errorf("第 %d 组: 非法 content 不能证明工具批次已完成", i)
		}
	}
}

func TestPiInvalidToolUpdate(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"terminatingBrokenRPC", "terminatingBrokenFile", "terminatingEmptyImage"} {
		f := newPiCase(t, "send", mode)
		err := f.run(t, false)
		rejected := errors.Is(err, native.ErrNative) || errors.Is(err, native.ErrBusy)
		if !rejected || slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" }) {
			t.Errorf("%s: 损坏的工具更新仍被视作完整", mode)
		}
	}
}

func TestPiCreateRenameSettings(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"afterNameModel", "afterNameLevel", "afterNameStateModel", "afterNameStateLevel", "afterNameSame"} {
		f := newPiCase(t, "create", mode)
		f.selectModel("other", "high")
		err := f.run(t, false)
		if !strings.HasSuffix(f.calls(t), "prompt set_session_name get_state") || strings.Count(f.calls(t), "prompt") != 1 {
			t.Fatalf("%s 没有到达改名回读或重发了提示词: %v %s", mode, err, f.calls(t))
		}
		done := slices.ContainsFunc(f.events, func(e wire.Event) bool { return e.Type == "done" })
		if mode == "afterNameSame" {
			if err != nil || !done {
				t.Fatal("改名阶段追加了一致设置，不应视作冲突", err)
			}
		} else if !errors.Is(err, native.ErrTargetChanged) || done {
			t.Errorf("%s: 改名后模型或档位矛盾仍确认成功: %v", mode, err)
		}
	}
}

func (s *piStub) afterName(t *testing.T) {
	t.Helper()
	switch s.mode {
	case "afterNameModel", "afterNameLevel", "afterNameSame":
		meta := strings.Replace(strings.Join(s.frames["meta"], "\n"), `"parentId":"g"`, `"parentId":"j"`, 1)
		if s.mode == "afterNameModel" {
			meta = strings.Replace(meta, "other", "foreign", 1)
		}
		if s.mode == "afterNameLevel" {
			meta = strings.Replace(meta, "high", "low", 1)
		}
		piAppend(t, s.path, meta)
	case "afterNameStateModel":
		s.provider = "foreign"
	case "afterNameStateLevel":
		s.level = "low"
	}
}

func (s *piStub) modelsEnabled() bool {
	if strings.HasPrefix(s.mode, "afterName") || strings.HasPrefix(s.mode, "badStop") || s.mode == "normalized" {
		return true
	}
	if strings.HasPrefix(s.mode, "terminating") || strings.HasPrefix(s.mode, "delayed") {
		return true
	}
	switch s.mode {
	case "model", "disclosure", "replaced", "staleResult", "invalidLevels", "mixedLevels", "clamp", "noLevel",
		"otherModel", "wrongMeta", "unrelated", "tool", "split", "intermediate", "wrongCall", "unsettled":
		return true
	}
	return false
}

func (s *piStub) availableModels() []string {
	if s.modelsEnabled() {
		return s.frames["models"]
	}
	switch s.mode {
	case "noModels", "invalidModels", "duplicate", "modelError", "invalidSuccess", "contradiction":
		return s.frames[s.mode]
	}
	return s.frames["unsupported"]
}

func (s *piStub) selection(t *testing.T, command string) []string {
	t.Helper()
	switch command {
	case "get_available_models":
		return s.availableModels()
	case "get_available_thinking_levels":
		if s.mode == "noLevel" || s.mode == "invalidLevels" || s.mode == "mixedLevels" {
			return s.frames[s.mode]
		}
		if s.provider == "stub" {
			return s.frames["currentLevels"]
		}
		return s.frames["levels"]
	case "set_model":
		s.provider = "other"
		if s.mode == "otherModel" {
			s.provider = "stub"
		}
		if !s.created && !strings.HasPrefix(s.mode, "delayed") {
			meta := s.frames["meta"][0]
			if s.mode == "wrongMeta" {
				meta = strings.Replace(meta, "other", "foreign", 1)
			}
			piAppend(t, s.path, meta)
			s.parent = "mc"
		}
		return s.frames["setModel"]
	case "set_thinking_level":
		if s.mode != "clamp" {
			s.level = "high"
		}
		if !s.created && !strings.HasPrefix(s.mode, "delayed") {
			piAppend(t, s.path, s.frames["meta"][1])
			s.parent = "tc"
			if s.mode == "unrelated" {
				s.external(t, s.parent)
			}
		}
		return s.frames["setLevel"]
	}
	t.Fatal("未知选择动作")
	return nil
}

func (s *piStub) structured(t *testing.T) []string {
	t.Helper()
	key := "rich" // 默认复用完整多轮消息。
	switch s.mode {
	case "badStopHidden", "badStopBoth", "badStopFile", "badStopCombined",
		"badStopLate", "badStopPhase", "badStopShifted":
		return s.badStop(t)
	case "tool", "intermediate", "wrongCall", "unsettled":
		key = "tool"
	case "split", "disclosure", "replaced", "normalized":
		key = s.mode
	case "staleResult", "delayedFill":
		key = "replaced"
	}
	if strings.HasPrefix(s.mode, "terminating") {
		key = "terminating"
	}
	if index, bad := strings.CutPrefix(s.mode, "terminatingBad"); bad {
		i, err := strconv.Atoi(index)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{key, key + "Saved"} {
			for j, line := range s.frames[k] {
				s.frames[k][j] = strings.Replace(line, `[{"type":"text","text":"one"}]`, s.frames["malformed"][i], 1)
			}
		}
	}
	lines, saved := slices.Clone(s.frames[key]), s.frames[key+"Saved"]
	body := strings.Join(saved, "\n")
	if s.created {
		piAppend(t, s.path, s.frames["session"][0])
	}
	if strings.HasPrefix(s.mode, "delayed") {
		meta := strings.Join(s.frames["meta"], "\n")
		if s.created {
			meta = strings.Replace(meta, `"parentId":"g"`, `"parentId":null`, 1)
		}
		switch s.mode {
		case "delayedModel", "delayedFill":
			meta = strings.Replace(meta, "other", "changed", 1)
		case "delayedLevel":
			meta = strings.Replace(meta, "high", "low", 1)
		}
		piAppend(t, s.path, meta)
		s.parent = "tc"
	} else if s.created {
		body = strings.ReplaceAll(body, `"@parent"`, `null`)
	}
	body = strings.ReplaceAll(body, "@parent", s.parent)
	switch s.mode {
	case "staleResult":
		body = strings.Replace(body, `,"hidden":true`, "", 1)
	case "terminatingBrokenRPC":
		broken := strings.Replace(lines[9], `[{"type":"text","text":"one"}]`, `{}`, 1)
		lines = slices.Insert(lines, 10, broken)
	case "terminatingBrokenFile":
		broken := strings.NewReplacer(`"last"`, `"later"`, `"v2"`, `"last"`, `[{"type":"text","text":"one"}]`, `{}`)
		body += "\n" + broken.Replace(saved[len(saved)-1])
	case "terminatingEmptyImage":
		body = strings.Replace(body, `{"type":"text","text":"one"}`, `{"type":"image"}`, 1)
		lines[9] = strings.Replace(lines[9], `{"type":"text","text":"one"}`, `{"type":"image"}`, 1)
	case "terminatingAbsent":
		body = strings.Replace(body, `,"content":[{"type":"text","text":"one"}]`, "", 1)
		lines[9] = strings.Replace(lines[9], `,"content":[{"type":"text","text":"one"}]`, "", 1)
	case "terminatingPartial":
		lines[5] = strings.Replace(lines[5], `"terminate":true`, `"terminate":false`, 1)
	case "terminatingMissing":
		body = strings.Join(saved[:len(saved)-1], "\n")
		body = strings.ReplaceAll(body, "@parent", s.parent)
	case "terminatingUnsettled":
		lines = lines[:len(lines)-1]
	case "terminatingBroken":
		piAppend(t, s.path, body)
		file, err := os.OpenFile(s.path, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.WriteString("{"); err != nil {
			t.Fatal(err)
		}
		return lines
	case "intermediate":
		body = strings.ReplaceAll(body, `"stop"`, `"toolUse"`)
		for i := range lines {
			lines[i] = strings.ReplaceAll(lines[i], `"stop"`, `"toolUse"`)
		}
	case "wrongCall":
		body = strings.ReplaceAll(body, "private-a", "another")
	case "unsettled":
		lines = lines[:len(lines)-1]
	}
	piAppend(t, s.path, body)
	s.parent = "r4"
	if key == "terminating" {
		s.parent = "last"
	}
	return lines
}
