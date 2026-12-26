package agentconnection_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func TestAgentProtocol(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("fixtures/protocol.json")
	if err != nil {
		t.Fatal(err)
	}
	var send wire.TaskInput
	if err := sonic.Unmarshal(raw, &send); err != nil {
		t.Fatal(err)
	}
	if send.Text != "  x\n" {
		t.Fatal("input whitespace changed")
	}
	encoded, err := sonic.Marshal(wire.PollResult{Task: &send})
	if err != nil {
		t.Fatal(err)
	}
	var poll wire.PollResult
	if err := sonic.Unmarshal(encoded, &poll); err != nil || poll.Task == nil || *poll.Task != send {
		t.Fatalf("poll round trip: %v", err)
	}
	check := func(in wire.TaskInput, valid bool) {
		t.Helper()
		err := command.ValidateTask(t.Context(), in)
		if valid && err != nil {
			t.Fatal(err)
		}
		if !valid && ierr.ToBizError(err, ierr.ErrInternal.BizError()).Code != 10006 {
			t.Fatalf("expected 10006 for %s, got %v", in.Action, err)
		}
	}
	check(send, true)
	in := send
	in.Text = strings.Repeat("界", 21845) + "x"
	check(in, true)
	in.Text += "x"
	check(in, false)
	in.Text = " \n"
	check(in, false)
	in.Text = "\xff"
	check(in, false)
	// 原文可提交但经 JSON 转义后超过单事件上限，不能留给已接单的守护进程拒绝。
	in.Text = strings.Repeat("\x01", 64<<10)
	check(in, false)
	in.Action, in.SessionID = "create", ""
	check(in, false)
	in.Text = strings.Repeat("\x01", 40<<10)
	check(in, true)
	// 最长序号、UTC 时间戳与 taskId 均计入回放帧，验证 262015 字节上下界。
	for _, delta := range []int{-1, 0, 1} {
		in.Text = strings.Repeat("\x01", 43638) + strings.Repeat("x", 6+delta)
		check(in, delta <= 0)
	}
	in.Text = strings.Repeat("\x01", 43645)
	check(in, false)
	in = send
	in.TaskID = "eb798ed8-1697-1e2a-a055-c71031c34992"
	check(in, false)
	in = send
	in.Action = "archive"
	check(in, false)
	in.Text = ""
	check(in, true)
	in.Action = "history"
	in.Before = "cursor"
	check(in, true)
	in.Before = "../local"
	check(in, false)
	in = send
	in.Action = "create"
	check(in, false)
	in.SessionID = ""
	check(in, true)
	in.Title = " " + strings.Repeat("界", 120) + " "
	check(in, true)
	in.Title += "x"
	check(in, false)
	in.Title = "a\nb"
	check(in, false)
	in = send
	in.Action, in.Title, in.Text = "rename", "abc", ""
	check(in, true)
	in.Before = "cursor"
	check(in, false)
	for _, extra := range []string{`"path":"/"`, `"userId":1`, `"shell":"sh"`, `"env":{}`, `"providerKey":"key"`, `"title":null`, `"before":""`, `"Text":"foo"`} {
		var out wire.TaskInput
		err := sonic.UnmarshalString(strings.TrimSuffix(strings.TrimSpace(string(raw)), "}")+","+extra+"}", &out)
		if ierr.ToBizError(err, ierr.ErrInternal.BizError()).Code != 10006 {
			t.Errorf("accepted %s: %v", extra, err)
		}
	}
	var report wire.ReportInput
	if sonic.UnmarshalString(`{"sessions":[{"providerKey":"key"}]}`, &report) == nil {
		t.Error("accepted unknown nested field")
	}
	var event wire.EventInput
	if sonic.UnmarshalString(`{"events":[{"type":"tool","args":[]}]}`, &event) == nil {
		t.Error("accepted tool arguments")
	}
	stream := wire.StreamEvent{TaskID: send.TaskID, Event: wire.Event{Type: "history", Seq: 1, Messages: []wire.Message{}}}
	line, err := sonic.MarshalString(stream)
	if err != nil || !strings.Contains(line, `"messages":[]`) || !strings.Contains(line, `"before":null`) || !strings.Contains(line, send.TaskID) {
		t.Fatalf("empty history: %s %v", line, err)
	}
}

const v2TaskID = "eb798ed8-1697-4e2a-a055-c71031c34992"

func TestAgentV2Protocol(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("fixtures/protocol.json")
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSuffix(strings.TrimSpace(string(raw)), "}")
	var send wire.TaskInput
	if err := sonic.UnmarshalString(base+`,"modelKey":"B","effort":"high"}`, &send); err != nil || !send.Valid() {
		t.Fatalf("send with selection: %v", err)
	}
	data, err := sonic.MarshalString(wire.PollResult{Task: &send})
	if err != nil || !strings.Contains(data, `"modelKey":"B"`) || !strings.Contains(data, `"effort":"high"`) {
		t.Fatalf("lost selection: %s %v", data, err)
	}
	var poll wire.PollResult
	if err := sonic.UnmarshalString(data, &poll); err != nil || poll.Task == nil || *poll.Task != send {
		t.Fatalf("poll round trip: %v", err)
	}
	var selected wire.TaskInput
	if err := sonic.UnmarshalString(base+`,"modelKey":"B"}`, &selected); err != nil || !selected.Valid() {
		t.Fatalf("model only: %v", err)
	}
	for _, action := range []string{"history", "archive", "rename"} {
		in := selected
		in.Action, in.Text = action, ""
		if action == "rename" {
			in.Title = "title"
		}
		if in.Valid() {
			t.Errorf("accepted modelKey on %s", action)
		}
	}
	var native wire.TaskInput
	if err := sonic.UnmarshalString(base+`,"followNative":true}`, &native); err != nil || !native.Valid() {
		t.Fatalf("follow native: %v", err)
	}
	native.Action, native.SessionID = "create", ""
	if !native.Valid() {
		t.Error("create cannot follow native")
	}
	for _, extra := range []string{
		`"effort":"high"`, `"modelKey":"B","followNative":true`, `"modelKey":"../local"`,
		`"modelKey":"B","provider":"custom"`, `"modelKey":null`, `"effort":""`, `"followNative":null`,
	} {
		var task wire.TaskInput
		if sonic.UnmarshalString(base+","+extra+"}", &task) == nil && task.Valid() {
			t.Errorf("accepted %s", extra)
		}
	}
}

func TestAgentV2Registration(t *testing.T) {
	t.Parallel()
	actor := port.Actor{UserID: 1, APIKeyID: 1, MachineID: strings.Repeat("a", 64)}
	reg := wire.RegisterInput{BootID: v2TaskID, Name: "host", OS: "os", Arch: "arm", Version: "dev"}
	for _, version := range []int{0, 1, 2, 3} {
		reg.ProtocolVersion = version
		err := command.ValidateRegister(actor, reg)
		if (err == nil) != (version == 1 || version == 2) {
			t.Errorf("registration v%d: %v", version, err)
		}
	}
}

func TestAgentV2Catalog(t *testing.T) {
	t.Parallel()
	actor := port.Actor{UserID: 1, APIKeyID: 1, MachineID: strings.Repeat("a", 64)}
	model := wire.ModelOption{
		Key: "B", Name: "Model B", Provider: "test", Efforts: []string{"low", "high"}, DefaultEffort: "high", IsDefault: true,
	}
	report := wire.ReportInput{
		BootID: v2TaskID, Harness: "codex", Status: "ready", Generation: 1, Parts: 1,
		Capabilities: []string{"send"}, Workspaces: []wire.Workspace{}, Sessions: []wire.Session{},
		ModelSelection: true, Models: []wire.ModelOption{model},
	}
	if err := command.ValidateReport(actor, report); err != nil {
		t.Fatal(err)
	}
	raw, err := sonic.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded wire.ReportInput
	if err := sonic.Unmarshal(raw, &decoded); err != nil || !decoded.ModelSelection || len(decoded.Models) != 1 ||
		decoded.Models[0].Key != "B" || !decoded.Models[0].IsDefault {
		t.Fatalf("report round trip: %s %v", raw, err)
	}
	page := wire.CatalogPage{ModelSelection: true, Models: report.Models}
	data, err := sonic.MarshalString(page)
	if err != nil || !strings.Contains(data, `"modelSelection":true`) || !strings.Contains(data, `"defaultEffort":"high"`) {
		t.Fatalf("catalog: %s %v", data, err)
	}
	for _, efforts := range [][]string{{"low"}, {"high", "high"}, {"high", ""}, {"high", "../x"}} {
		report.Models[0].Efforts = efforts
		if command.ValidateReport(actor, report) == nil {
			t.Errorf("accepted efforts %v with high default", efforts)
		}
	}
	report.Models[0] = model
	report.ModelSelection = false
	if command.ValidateReport(actor, report) == nil {
		t.Error("accepted models without modelSelection")
	}
	report.ModelSelection, report.Models = true, nil
	if err := command.ValidateReport(actor, report); err != nil {
		t.Fatalf("empty model catalog: %v", err)
	}
	report.Sessions = []wire.Session{{
		WorkspaceID: actor.MachineID, SessionID: actor.MachineID, Title: "session", UpdatedAt: time.Now(),
		Capabilities: []string{"send"}, ModelKey: "B", Effort: "high", FollowNative: true,
	}}
	if command.ValidateReport(actor, report) == nil {
		t.Error("accepted mixed session preferences")
	}
}

func TestAgentV2Event(t *testing.T) {
	t.Parallel()
	actor := port.Actor{UserID: 1, APIKeyID: 1, MachineID: strings.Repeat("a", 64)}
	check := func(e wire.Event, valid bool) {
		t.Helper()
		e.Seq = 1
		in := wire.EventInput{BootID: v2TaskID, TaskID: v2TaskID, Events: []wire.Event{e}}
		if err := command.ValidateEvent(actor, in); (err == nil) != valid {
			t.Errorf("event %s, op %s: want valid=%t, got %v", e.Type, e.Op, valid, err)
		}
		if !valid {
			return
		}
		data, err := sonic.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var decoded wire.EventInput
		if err := sonic.Unmarshal(data, &decoded); err != nil || command.ValidateEvent(actor, decoded) != nil {
			t.Fatalf("event %s, op %s: round trip failed: %v", e.Type, e.Op, err)
		}
	}
	empty := ""
	tool := wire.Part{ID: "p", Type: "tool", CallID: "c", Name: "read", Phase: "finished", Output: &empty}
	e := wire.Event{Type: "part", MessageID: "m", Op: "put", Part: &tool}
	check(e, true)
	line, err := sonic.MarshalString(wire.StreamEvent{TaskID: v2TaskID, Event: e})
	if err != nil || !strings.Contains(line, `"output":""`) || !strings.Contains(line, `"callId":"c"`) {
		t.Fatalf("lost empty output: %s %v", line, err)
	}
	var stream wire.StreamEvent
	if err := sonic.UnmarshalString(line, &stream); err != nil || stream.TaskID != v2TaskID || stream.Part == nil ||
		stream.Part.Output == nil || *stream.Part.Output != "" || stream.Part.Input != nil {
		t.Fatalf("stream round trip: %s %v", line, err)
	}
	e.Op = "append"
	check(e, false)
	e.Op = "merge"
	check(e, false)
	e.Op = "put"
	tool.Phase = "started"
	check(e, false)
	tool.Phase = "finished"
	large := strings.Repeat("x", 16*1024+1)
	tool.Input = &large
	check(e, false)
	tool.Input, tool.Output = nil, &large
	check(e, false)
	tool.Output = nil
	line, err = sonic.MarshalString(e)
	if err != nil || strings.Contains(line, `"output"`) {
		t.Fatalf("unexpected output: %s %v", line, err)
	}
	e.Part = &wire.Part{ID: "p", Type: "reasoning", Text: large, Summary: true}
	check(e, false)
	e.Part.Text = large[1:]
	check(e, true)
	e.Op = "append"
	check(e, true)
	e.Part.Type = "text"
	check(e, false)
	e.Part.Summary = false
	check(e, true)
	e.Text = "legacy"
	check(e, false)
	check(wire.Event{Type: "delta", MessageID: "m", Text: "legacy"}, true)
	check(wire.Event{Type: "tool", ToolID: "t", Name: "read", Phase: "finished"}, true)
	check(wire.Event{Type: "done", SessionID: actor.MachineID, RoutedModel: "C"}, true)
	check(wire.Event{Type: "bound", SessionID: actor.MachineID, RoutedModel: "C"}, false)
	check(wire.Event{Type: "history", Messages: []wire.Message{}}, true)
	msg := wire.Message{MessageID: "m", Role: "assistant", CreatedAt: time.Now(), Parts: []wire.Part{tool}}
	history := wire.Event{Type: "history", Messages: []wire.Message{msg}}
	check(history, true)
	history.Messages[0].Text = "legacy"
	check(history, false)
	history.Messages[0].Parts = nil
	check(history, true)
	history.Messages[0] = msg
	history.Messages[0].Role = "user"
	check(history, false)
	history.Messages[0].Parts = []wire.Part{{ID: "p", Type: "text", Text: "question"}}
	check(history, true)
	history.Messages[0].Parts = append(history.Messages[0].Parts, history.Messages[0].Parts[0])
	check(history, false)
}

func TestAgentV2ReasoningBatchLimit(t *testing.T) {
	t.Parallel()
	actor := port.Actor{UserID: 1, APIKeyID: 1, MachineID: strings.Repeat("a", 64)}
	part := func(op, text string) wire.Event {
		return wire.Event{
			Type: "part", MessageID: "m", Op: op,
			Part: &wire.Part{ID: "p", Type: "reasoning", Text: text},
		}
	}
	check := func(valid bool, events ...wire.Event) {
		t.Helper()
		for i := range events {
			events[i].Seq = int64(i + 1)
		}
		in := wire.EventInput{BootID: v2TaskID, TaskID: v2TaskID, Events: events}
		err := command.ValidateEvent(actor, in)
		if valid && err != nil || !valid && ierr.ToBizError(err, ierr.ErrInternal.BizError()).Code != 10006 {
			t.Errorf("want valid=%t, got %v", valid, err)
		}
	}
	full := strings.Repeat("x", 16*1024)
	one := part("append", "x")
	check(false, part("put", full), one)
	check(true, part("append", full[3:]), part("append", "界"))
	check(false, part("append", full[3:]), part("append", "界"), one)
	check(true, part("append", full), part("put", "x"), part("append", full[1:]))
	otherPart := part("append", full)
	otherPart.Part.ID = "other"
	otherMessage := part("append", full)
	otherMessage.MessageID = "other"
	check(true, part("put", full), otherPart, otherMessage)
	check(false, part("put", full), otherPart, otherMessage, one)
}

func TestAgentV2StrictFields(t *testing.T) {
	t.Parallel()
	var report wire.ReportInput
	var event wire.EventInput
	for _, extra := range []string{
		`"models":[{"key":"B","raw":{}}]`, `"models":[{"key":"B","efforts":[],"provider":null}]`,
		`"sessions":[{"effort":null}]`, `"modelSelection":null`,
	} {
		if sonic.UnmarshalString(`{"baseRevision":0,"part":0,`+extra+`}`, &report) == nil {
			t.Errorf("accepted %s", extra)
		}
	}
	for _, extra := range []string{
		`"part":{"type":"tool","raw":{}}`, `"part":{"type":"text","text":"x","input":null}`,
		`"part":{"type":"text","text":"x","summary":false}`, `"part":{"type":"tool","output":null}`,
		`"messages":[{"text":"","parts":[{"type":"text","text":"x"}]}]`, `"messages":[{"text":"x","parts":null}]`,
		`"op":null`, `"routedModel":""`, `"part":null`,
	} {
		if sonic.UnmarshalString(`{"events":[{`+extra+`}]}`, &event) == nil {
			t.Errorf("accepted %s", extra)
		}
	}
}

func TestAgentProtocolRequiredZeroValues(t *testing.T) {
	t.Parallel()
	var report wire.ReportInput
	var poll wire.PollInput
	for _, tc := range []struct {
		data  string
		dst   any
		valid bool
	}{
		{`{"baseRevision":0,"part":0,"generation":1,"parts":1}`, &report, true},
		{`{"part":0,"generation":1,"parts":1}`, &report, false},
		{`{"baseRevision":null,"part":0,"generation":1,"parts":1}`, &report, false},
		{`{"baseRevision":0,"generation":1,"parts":1}`, &report, false},
		{`{"baseRevision":0,"part":null,"generation":1,"parts":1}`, &report, false},
		{`{"capacity":0,"activeTaskIds":[]}`, &poll, true},
		{`{"activeTaskIds":[]}`, &poll, false},
		{`{"capacity":null,"activeTaskIds":[]}`, &poll, false},
	} {
		err := sonic.UnmarshalString(tc.data, tc.dst)
		if tc.valid && err != nil || !tc.valid && ierr.ToBizError(err, ierr.ErrInternal.BizError()).Code != 10006 {
			t.Errorf("unexpected result for %s: %v", tc.data, err)
		}
	}
}
