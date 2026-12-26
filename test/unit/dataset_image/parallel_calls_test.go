package dataset_image

import (
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/dataset/converter"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/domain/session"
)

func TestExportParallelCallsAndReversedReplies(t *testing.T) {
	t.Parallel()
	request := msgWith(enum.RoleAssistant, textPart("checking"))
	request.Message.ToolCalls = []*vo.UnifiedToolCall{
		{ID: "a", Name: "inspect", Arguments: "first"},
		{ID: "b", Name: "inspect", Arguments: "second"},
	}
	b := msgWith(enum.RoleTool, textPart("second result"))
	b.Message.ToolCallID = "b"
	a := msgWith(enum.RoleUser, textPart("first result"))
	a.Message.ToolCallID = "a"
	rows := []*session.MessageDetailProjection{request, b, a}
	line, err := converter.MarshalJSONLine(converter.ConvertSession(rows, nil))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Turns []struct {
			From  string               `json:"from"`
			Name  string               `json:"name"`
			Calls []vo.UnifiedToolCall `json:"function_calls"`
		} `json:"conversations"`
	}
	if err := sonic.Unmarshal(line, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Turns) != 3 || len(decoded.Turns[0].Calls) != 2 {
		t.Fatalf("parallel tools lost: %s", line)
	}
	for i, tc := range request.Message.ToolCalls {
		if decoded.Turns[0].Calls[i] != *tc {
			t.Errorf("changed call %d: %s", i, line)
		}
	}
	for i, id := range []string{"b", "a"} {
		if got := decoded.Turns[i+1]; got.From != "function" || got.Name != id {
			t.Errorf("reply %d not linked: %s", i, line)
		}
	}
}

func TestExportSingleFunctionShape(t *testing.T) {
	t.Parallel()
	m := msgWith(enum.RoleAssistant)
	m.Message.ToolCalls = []*vo.UnifiedToolCall{{ID: "single", Name: "read", Arguments: "{}"}}
	got := converter.ConvertSession([]*session.MessageDetailProjection{m}, nil)
	if call := got.Conversations[0].FunctionCall; call == nil || call.Name != "read" || call.Arguments != "{}" {
		t.Fatalf("single call no longer uses function_call: %+v", got)
	}
}
