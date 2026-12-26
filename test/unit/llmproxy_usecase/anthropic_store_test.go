package llmproxy_usecase

import (
	"os"
	"slices"
	"testing"

	"github.com/bytedance/sonic"

	dataset "github.com/hcd233/aris-mass/internal/application/dataset/converter"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/domain/session"
	"github.com/hcd233/aris-mass/internal/dto"
)

func TestAnthropicStoreNilBlocks(t *testing.T) {
	t.Parallel()
	id, text := "call", "hello"
	result := &dto.AnthropicContentBlock{
		Type: enum.AnthropicContentBlockTypeToolResult, ToolUseID: &id,
		Content: &dto.AnthropicToolResultContent{Text: "done"},
	}
	plain := &dto.AnthropicContentBlock{Type: enum.AnthropicContentBlockTypeText, Text: &text}
	for _, tc := range []struct {
		blocks []*dto.AnthropicContentBlock
		want   []string
	}{
		{blocks: []*dto.AnthropicContentBlock{nil, result}, want: []string{"call:done"}},
		{blocks: []*dto.AnthropicContentBlock{result, nil}, want: []string{"call:done"}},
		{blocks: []*dto.AnthropicContentBlock{result, nil, {}, result}, want: []string{"call:done", "call:done"}},
		{blocks: []*dto.AnthropicContentBlock{nil, plain, nil}, want: []string{":hello"}},
	} {
		messages, err := converter.FromAnthropicMessageForStore(&dto.AnthropicMessageParam{
			Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Blocks: tc.blocks},
		})
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(messages))
		for _, msg := range messages {
			if msg.Content == nil {
				t.Fatal("unexpected empty message")
			}
			got = append(got, msg.ToolCallID+":"+msg.Content.Text)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("messages = %v, want %v", got, tc.want)
		}
	}
}

func TestAnthropicStoreRejectsNilMessageOrOnlyNilBlocks(t *testing.T) {
	t.Parallel()
	for _, msg := range []*dto.AnthropicMessageParam{
		nil,
		{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Blocks: []*dto.AnthropicContentBlock{nil}}},
	} {
		if got, err := converter.FromAnthropicMessageForStore(msg); err == nil || len(got) != 0 {
			t.Fatalf("invalid message yielded %+v, err = %v", got, err)
		}
		if got, err := converter.FromAnthropicMessage(msg); err == nil || got != nil {
			t.Fatalf("invalid single message yielded %+v, err = %v", got, err)
		}
	}
}

func TestAnthropicStoreParallelToolResults(t *testing.T) {
	t.Parallel()
	checkAnthropicToolResults(t, "", 1)
}

func TestAnthropicCaptureParallelToolResults(t *testing.T) {
	t.Parallel()
	checkAnthropicToolResults(t, "/save", 0)
}

func TestAnthropicOmitCaptureParallelToolResults(t *testing.T) {
	t.Parallel()
	checkAnthropicToolResults(t, "ignore", 0)
}

func checkAnthropicToolResults(t *testing.T, trigger string, wantOutputs int) {
	t.Helper()
	body, err := os.ReadFile("fixtures/anthropic_parallel_tool_results.json")
	if err != nil {
		t.Fatal(err)
	}
	var req dto.AnthropicCreateMessageReq
	if err := sonic.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	var checker usecase.TriggerChecker
	if trigger != "" {
		checker = newRealTriggerService(t)
		if trigger == "ignore" {
			req.Messages[0].Content.Text = "inspect /save"
		}
		req.Messages = append(req.Messages,
			&dto.AnthropicMessageParam{Role: enum.RoleAssistant, Content: &dto.AnthropicMessageContent{Text: "ok"}},
			&dto.AnthropicMessageParam{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: trigger}},
		)
	}
	proxy := &mockAnthropicProxyForOpenAI{}
	submitter := &captureTaskSubmitter{}
	uc := usecase.NewAnthropicUseCase(
		&mockResolver{resolveEndpoint: buildAnthropicTestEndpoint(), resolveModel: buildAnthropicTestModel()},
		&mockAnthropicListModels{},
		&mockAnthropicCountTokens{},
		proxy,
		&mockOpenAIProxy{},
		submitter,
		checker,
		nil,
		nil,
		nil,
	)
	if _, err := uc.CreateMessage(t.Context(), &dto.AnthropicCreateMessageRequest{Body: &req}); err != nil {
		t.Fatal(err)
	}
	if wantForward := trigger != "/save"; proxy.messageUnaryCalled != wantForward {
		t.Fatalf("forwarded = %v, want %v", proxy.messageUnaryCalled, wantForward)
	}
	if len(submitter.storeTasks) != 1 {
		t.Fatalf("store tasks = %d, want 1", len(submitter.storeTasks))
	}
	task := submitter.storeTasks[0]
	if task.OutputCount != wantOutputs {
		t.Errorf("output count = %d, want %d", task.OutputCount, wantOutputs)
	}
	messages := task.Messages
	if len(messages) != 8 {
		t.Fatalf("stored %d messages, want question, calls, b, user, a, c, user, answer", len(messages))
	}
	rows := make([]*session.MessageDetailProjection, len(messages))
	for i, msg := range messages {
		if i >= 2 && i <= 6 && msg.Role != enum.RoleUser {
			t.Errorf("stored role at %d = %q, want user", i, msg.Role)
		}
		rows[i] = &session.MessageDetailProjection{Message: msg}
	}
	export := dataset.ConvertSessionWithImages(rows, nil, func(part *vo.UnifiedContentPart) (string, bool) {
		return part.ImageURL, true
	})
	calls := export.Conversations[1].FunctionCalls
	if len(calls) != 3 || calls[0].ID != "a" || calls[1].ID != "b" || calls[2].ID != "c" {
		t.Fatalf("parallel calls = %+v", calls)
	}
	want := []dataset.ShareGPTMessage{
		{From: "function", Name: "b", Value: "second\n<image>\ndetail"},
		{From: "user", Value: "compare\n<image>\nwith"},
		{From: "function", Name: "a", Value: "<image>\nfirst"},
		{From: "function", Name: "c", Value: "third"},
		{From: "user", Value: "summarize"},
		{From: "assistant", Value: "ok"},
	}
	for i, expected := range want {
		got := export.Conversations[i+2]
		if got.From != expected.From || got.Name != expected.Name || got.Value != expected.Value {
			t.Errorf("turn %d = %+v, want %+v", i+2, got, expected)
		}
	}
	images := []string{"data:image/png;base64,iVBORw0KGgo=", "https://example.com/user.png", "https://example.com/a.png"}
	if !slices.Equal(export.Images, images) {
		t.Errorf("images = %v, want %v", export.Images, images)
	}
}
