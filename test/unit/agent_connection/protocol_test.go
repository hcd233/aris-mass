package agentconnection_test

import (
	"os"
	"strings"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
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
