package chat_to_response

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/dto"
)

const anthropicSSE = `event: response.output_text.delta
data: {"item_id":"msg_1","delta":"Hello"}

event: response.completed
data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello"}]}],"usage":{"input_tokens":10,"output_tokens":3,"total_tokens":13}}}

`

// Messages 客户端 → Responses-only 上游：请求按 Anthropic→Chat→Responses 组合转换，
// 非流式客户端收到聚合后的 Anthropic Message。
func TestAnthropicToResponse_ViaResponseUnary(t *testing.T) {
	t.Parallel()
	f := newFixture(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, anthropicSSE)
	})

	reqBody := `{"model":"c2r-alias","max_tokens":64,"system":"sys","messages":[{"role":"user","content":"hi"}],"stream":false}`
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		f.baseURL+"/api/anthropic/v1/messages", bytes.NewReader([]byte(reqBody)))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testAPIKey)
	req.Header.Set("X-Api-Key", testAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("send request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body: %s", resp.StatusCode, respBody)
	}

	var upstreamReq dto.OpenAICreateResponseReq
	if err := sonic.Unmarshal(f.capture.lastBody(t), &upstreamReq); err != nil {
		t.Fatalf("upstream body unmarshal: %v", err)
	}
	if f.capture.path != "/responses" {
		t.Fatalf("upstream path = %q, want /responses", f.capture.path)
	}
	if upstreamReq.Stream == nil || !*upstreamReq.Stream {
		t.Fatal("upstream stream must be true")
	}
	if upstreamReq.Store == nil || *upstreamReq.Store {
		t.Fatal("translated request must keep store=false")
	}
	if upstreamReq.Instructions == nil || *upstreamReq.Instructions != "sys" {
		t.Fatalf("instructions = %v", upstreamReq.Instructions)
	}
	if upstreamReq.Model == nil || *upstreamReq.Model != "gpt-up" {
		t.Fatalf("upstream model = %v", upstreamReq.Model)
	}

	var msg dto.AnthropicMessage
	if err := sonic.Unmarshal(respBody, &msg); err != nil {
		t.Fatalf("anthropic message unmarshal: %v", err)
	}
	if msg.Type != "message" || msg.Model != "c2r-alias" {
		t.Fatalf("message meta = %+v", msg)
	}
	if len(msg.Content) == 0 || msg.Content[0].Text == nil || *msg.Content[0].Text != "Hello" {
		got := "<nil>"
		if len(msg.Content) > 0 && msg.Content[0].Text != nil {
			got = *msg.Content[0].Text
		}
		t.Fatalf("content text = %q, want %q", got, "Hello")
	}
}
