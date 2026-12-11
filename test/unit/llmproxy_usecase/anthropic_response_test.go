package llmproxy_usecase

import (
	"context"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/dto"
)

func buildResponseOnlyEndpoint() *aggregate.Endpoint {
	ep, _ := aggregate.CreateEndpoint(2, "codex-endpoint", "https://chatgpt.example.com", "", "sk-test", false, true, false, false, enum.EndpointAuthAPIKey)
	return ep
}

func newAnthropicUseCaseForResponse(t *testing.T, proxy *mockOpenAIProxy) port.AnthropicUseCase {
	t.Helper()
	resolver := &mockResolver{resolveEndpoint: buildResponseOnlyEndpoint(), resolveModel: buildAnthropicTestModel()}
	return usecase.NewAnthropicUseCase(
		resolver,
		&mockAnthropicListModels{},
		&mockAnthropicCountTokens{},
		&mockAnthropicProxyForAnthropic{},
		proxy,
		&mockTaskSubmitter{},
		nil,
		nil,
		nil,
		nil,
	)
}

func TestAnthropicCreateMessage_ViaResponseStream(t *testing.T) {
	t.Parallel()

	proxy := &mockOpenAIProxy{}
	uc := newAnthropicUseCaseForResponse(t, proxy)
	stream := true
	req := &dto.AnthropicCreateMessageRequest{Body: &dto.AnthropicCreateMessageReq{
		Model:    "claude-alias",
		Messages: []*dto.AnthropicMessageParam{{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: "Hello"}}},
		Stream:   &stream,
	}}

	result, err := uc.CreateMessage(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateMessage() error: %v", err)
	}
	streamResult, ok := result.(*port.StreamResult)
	if !ok {
		t.Fatalf("result = %T, want *port.StreamResult", result)
	}
	if streamResult.Protocol != enum.ProtocolKindAnthropic {
		t.Fatalf("protocol = %v, want anthropic", streamResult.Protocol)
	}

	sink := &collectEventSink{}
	upstreamStream, err := streamResult.Open()
	if err != nil {
		t.Fatalf("stream open error: %v", err)
	}
	if err := upstreamStream.Read(context.Background(), sink); err != nil {
		t.Fatalf("stream read error: %v", err)
	}
	if !proxy.readResponseStreamCalled {
		t.Fatal("ReadCreateResponseStream was not called")
	}
	if !sinkHasEvent(sink, enum.AnthropicSSEEventTypeMessageStart) || !sinkHasEvent(sink, enum.AnthropicSSEEventTypeMessageStop) {
		t.Fatalf("events = %+v, want message_start and message_stop", sink.events)
	}
}

func TestAnthropicCreateMessage_ViaResponseUnary(t *testing.T) {
	t.Parallel()

	proxy := &mockOpenAIProxy{}
	uc := newAnthropicUseCaseForResponse(t, proxy)
	stream := false
	req := &dto.AnthropicCreateMessageRequest{Body: &dto.AnthropicCreateMessageReq{
		Model:    "claude-alias",
		Messages: []*dto.AnthropicMessageParam{{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: "Hello"}}},
		Stream:   &stream,
	}}

	result, err := uc.CreateMessage(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateMessage() error: %v", err)
	}
	jsonResult, ok := result.(*port.JSONResult)
	if !ok {
		t.Fatalf("result = %T, want *port.JSONResult", result)
	}
	body := string(jsonResult.Body)
	if !strings.Contains(body, `"type":"message"`) || !strings.Contains(body, `"text":"ok"`) {
		t.Fatalf("body = %s", body)
	}
}

func sinkHasEvent(sink *collectEventSink, event string) bool {
	for _, got := range sink.events {
		if got[0] == event {
			return true
		}
	}
	return false
}
