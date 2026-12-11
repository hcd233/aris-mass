package converter

import (
	"strings"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
)

func TestAnthropicToResponseRequestComposition(t *testing.T) {
	t.Parallel()

	system := "be helpful"
	userText := "hello"
	toolName := "lookup"
	toolDesc := "look up a value"
	toolID := "call_1"
	toolInput := `{"q":"x"}`
	toolResult := "found"

	anthropicReq := &dto.AnthropicCreateMessageReq{
		Model:     "claude-alias",
		MaxTokens: 1024,
		System:    &dto.AnthropicMessageContent{Text: system},
		Messages: []*dto.AnthropicMessageParam{
			{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: userText}},
			{Role: enum.RoleAssistant, Content: &dto.AnthropicMessageContent{Blocks: []*dto.AnthropicContentBlock{{
				Type:  enum.AnthropicContentBlockTypeToolUse,
				ID:    &toolID,
				Name:  &toolName,
				Input: sonic.NoCopyRawMessage(toolInput),
			}}}},
			{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Blocks: []*dto.AnthropicContentBlock{{
				Type:      enum.AnthropicContentBlockTypeToolResult,
				ToolUseID: &toolID,
				Content:   &dto.AnthropicToolResultContent{Text: toolResult},
			}}}},
		},
		Tools: []*dto.AnthropicTool{{Name: &toolName, Description: &toolDesc}},
	}

	chatReq, err := (&converter.OpenAIProtocolConverter{}).FromAnthropicRequest(anthropicReq)
	if err != nil {
		t.Fatalf("FromAnthropicRequest error: %v", err)
	}
	responseReq, err := (&converter.ResponseProtocolConverter{}).ToResponseRequest(chatReq)
	if err != nil {
		t.Fatalf("ToResponseRequest error: %v", err)
	}

	if lo.FromPtr(responseReq.Instructions) != system {
		t.Fatalf("instructions = %q, want %q", lo.FromPtr(responseReq.Instructions), system)
	}
	if !lo.FromPtr(responseReq.Stream) {
		t.Fatal("response stream must be forced true")
	}
	if responseReq.Store == nil || lo.FromPtr(responseReq.Store) {
		t.Fatal("chat-derived response must keep store=false")
	}
	if len(responseReq.Tools) != 1 || responseReq.Tools[0].Function == nil || responseReq.Tools[0].Function.Name != toolName {
		t.Fatalf("tools = %+v", responseReq.Tools)
	}

	var functionCall, functionOutput bool
	for _, item := range responseReq.Input.Items {
		switch lo.FromPtr(item.Type) {
		case enum.ResponseInputItemTypeFunctionCall:
			functionCall = true
		case enum.ResponseInputItemTypeFunctionCallOutput:
			functionOutput = true
		}
	}
	if !functionCall || !functionOutput {
		t.Fatalf("input items missing tool history: call=%v output=%v", functionCall, functionOutput)
	}
}

func TestResponseToAnthropicStreamChain(t *testing.T) {
	t.Parallel()

	chatStream := converter.NewResponseToChatStreamConverter("claude-alias")
	anthropicConv := &converter.OpenAIProtocolConverter{}
	tracker := converter.NewSSEContentBlockTracker()

	events := [][2]string{
		{enum.ResponseStreamEventOutputTextDelta, `{"item_id":"msg_1","delta":"Hello"}`},
		{enum.ResponseStreamEventOutputItemAdded, `{"output_index":1,"item":{"id":"fc_1","type":"function_call","call_id":"call_1","name":"lookup"}}`},
		{enum.ResponseStreamEventFunctionCallArgumentsDelta, `{"item_id":"fc_1","delta":"{\"q\":\"x\"}"}`},
		{enum.ResponseStreamEventCompleted, `{"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`},
	}

	isFirst := true
	var anthropicEvents []dto.AnthropicSSEEvent
	for _, ev := range events {
		chunks, err := chatStream.HandleEvent(ev[0], []byte(ev[1]))
		if err != nil {
			t.Fatalf("HandleEvent(%s) error: %v", ev[0], err)
		}
		for _, chunk := range chunks {
			converted, convErr := anthropicConv.ToAnthropicSSEResponse(chunk, isFirst, "claude-alias", tracker)
			if convErr != nil {
				t.Fatalf("ToAnthropicSSEResponse error: %v", convErr)
			}
			isFirst = false
			anthropicEvents = append(anthropicEvents, converted...)
		}
	}

	var sawStart, sawText, sawToolStart, sawToolDelta, sawMessageDelta bool
	for _, event := range anthropicEvents {
		data := string(event.Data)
		switch event.Event {
		case enum.AnthropicSSEEventTypeMessageStart:
			sawStart = true
		case enum.AnthropicSSEEventTypeContentBlockStart:
			if strings.Contains(data, enum.AnthropicContentBlockTypeText) {
				sawText = true
			}
			if strings.Contains(data, enum.AnthropicContentBlockTypeToolUse) {
				sawToolStart = true
			}
		case enum.AnthropicSSEEventTypeContentBlockDelta:
			if strings.Contains(data, "input_json_delta") {
				sawToolDelta = true
			}
		case enum.AnthropicSSEEventTypeMessageDelta:
			sawMessageDelta = true
		}
	}

	if !sawStart || !sawText || !sawToolStart || !sawToolDelta || !sawMessageDelta {
		t.Fatalf(
			"missing events: start=%v text=%v toolStart=%v toolDelta=%v messageDelta=%v events=%+v",
			sawStart,
			sawText,
			sawToolStart,
			sawToolDelta,
			sawMessageDelta,
			anthropicEvents,
		)
	}
}
