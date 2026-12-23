package chat_to_response

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"testing"

	"github.com/bytedance/sonic"
)

// TestNativeResponsesPreservesEmptyContentArray 回归线上 400 invalid_type：
// /api/openai/v1/responses 原生转发必须保留 reasoning.content 与
// function_call_output.output 的空数组形态，不能改写成空字符串。
func TestNativeResponsesPreservesEmptyContentArray(t *testing.T) {
	t.Parallel()
	f := newFixture(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_union","object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
	})
	body, err := os.ReadFile("fixtures/requests/response_reasoning_empty_content.json")
	if err != nil {
		t.Fatalf("read request fixture: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.baseURL+"/api/openai/v1/responses", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("post responses: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out, readErr := io.ReadAll(resp.Body); readErr != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d response=%s err=%v", resp.StatusCode, out, readErr)
	}

	var wire struct {
		Input []map[string]any `json:"input"`
	}
	if err := sonic.Unmarshal(f.capture.lastBody(t), &wire); err != nil {
		t.Fatalf("unmarshal upstream body: %v", err)
	}
	if len(wire.Input) != 4 {
		t.Fatalf("upstream input len = %d, want 4", len(wire.Input))
	}
	if content, ok := wire.Input[1]["content"].([]any); !ok || len(content) != 0 {
		t.Fatalf("upstream reasoning content = %#v, want empty array", wire.Input[1]["content"])
	}
	if output, ok := wire.Input[3]["output"].([]any); !ok || len(output) != 0 {
		t.Fatalf("upstream function_call_output output = %#v, want empty array", wire.Input[3]["output"])
	}
}
