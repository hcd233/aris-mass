package chat_to_response

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/dto"
)

// Chat 客户端翻译到 Anthropic 上游时，开关开启且前缀足够长应注入顶层缓存断点。
// 非并行：修改全局配置开关，避免与其他并行用例串扰。
func TestChatToAnthropicAutoCacheControl(t *testing.T) { //nolint:paralleltest // toggles global gateway config to isolate the assertion
	previous := config.GatewayAutoCacheControl
	config.GatewayAutoCacheControl = true
	t.Cleanup(func() { config.GatewayAutoCacheControl = previous })

	f := newFixture(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"gpt-up","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":2}}`)
	}, true)

	system := strings.Repeat("long system prompt ", 400)
	reqBody, err := sonic.Marshal(map[string]any{
		"model":  "c2r-alias",
		"stream": false,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": "hi"},
		},
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		f.baseURL+"/api/openai/v1/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testAPIKey)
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

	if f.capture.path != "/messages" {
		t.Fatalf("upstream path = %q, want /messages", f.capture.path)
	}
	var upstreamReq dto.AnthropicCreateMessageReq
	if err := sonic.Unmarshal(f.capture.lastBody(t), &upstreamReq); err != nil {
		t.Fatalf("upstream body unmarshal: %v", err)
	}
	if upstreamReq.CacheControl == nil || upstreamReq.CacheControl.Type != "ephemeral" {
		t.Fatalf("cache_control = %+v, want ephemeral", upstreamReq.CacheControl)
	}
}
