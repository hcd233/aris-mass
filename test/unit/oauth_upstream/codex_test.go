package transport_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

// TestCodexOAuthUpstreamTransform 转发到 Codex OAuth 端点时：
// 补 chatgpt-account-id/originator/UA/accept；body 强制 store=false、stream=true、
// 清除不接受字段、补 reasoning.summary 与 include。
func TestCodexOAuthUpstreamTransform(t *testing.T) {
	t.Parallel()

	var gotHeader http.Header
	var gotBody map[string]any // 测试内局部容器
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body) //nolint:errcheck // 测试辅助读取
		_ = sonic.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", constant.HTTPContentTypeEventStream)
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer mock.Close()

	guard := transport.NewEndpointGuard(nil)
	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), guard)
	ep := vo.NewUpstreamEndpointFromCredential("gpt-5-codex", "codex-token-1", mock.URL, enum.EndpointAuthOAuthOpenAI, "acc-1", "oauth:9")

	// 模拟客户端透传 aris 侧密钥（Review Focus 3：OAuth 转发必须删除，不得到达上游）
	ctx := context.WithValue(t.Context(), constant.CtxKeyPassthroughHeaders, map[string]string{
		constant.HTTPHeaderAPIKey: "sk-aris-secret",
	})
	body := []byte(`{"model":"gpt-5-codex","store":true,"stream":false,"temperature":0.9,"top_p":0.5,"max_output_tokens":1234,"metadata":{"k":"v"},"user":"u","truncation":"auto","prompt_cache_retention":"24h","safety_identifier":"s","stream_options":{"include_usage":true},"reasoning":{"effort":"medium"},"input":"hello"}`)
	stream, err := proxy.OpenCreateResponseStream(ctx, ep, body)
	if err != nil {
		t.Fatalf("open response stream: %v", err)
	}
	_, _ = io.Copy(io.Discard, stream) //nolint:errcheck // 读尽以便服务端断言完成
	_ = stream.Close()                 //nolint:errcheck // 测试辅助关闭

	// headers：Codex 身份与账户头；x-api-key 必须被删除
	if got := gotHeader.Get(constant.HTTPHeaderAPIKey); got != "" {
		t.Fatalf("x-api-key must be dropped for codex oauth upstream, got %q", got)
	}
	if got := gotHeader.Get(constant.HTTPHeaderChatGPTAccountID); got != "acc-1" {
		t.Fatalf("chatgpt-account-id = %q", got)
	}
	if got := gotHeader.Get(constant.HTTPHeaderOriginator); got != constant.OAuthCodexOriginator {
		t.Fatalf("originator = %q", got)
	}
	if got := gotHeader.Get(constant.HTTPHeaderUserAgent); got != constant.OAuthCodexUserAgent {
		t.Fatalf("user-agent = %q", got)
	}
	if got := gotHeader.Get(constant.HTTPHeaderAccept); got != constant.HTTPContentTypeEventStream {
		t.Fatalf("accept = %q", got)
	}
	if got := gotHeader.Get(constant.HTTPHeaderAuthorization); got != constant.HTTPAuthBearerPrefix+"codex-token-1" {
		t.Fatalf("authorization = %q", got)
	}

	// body：强制字段与清理
	if store, _ := gotBody["store"].(bool); store {
		t.Fatalf("store must be forced false, got %#v", gotBody["store"])
	}
	if stream_, _ := gotBody["stream"].(bool); !stream_ {
		t.Fatalf("stream must be forced true, got %#v", gotBody["stream"])
	}
	for _, field := range []string{"temperature", "top_p", "max_output_tokens", "metadata", "user", "truncation", "prompt_cache_retention", "safety_identifier", "stream_options"} {
		if _, ok := gotBody[field]; ok {
			t.Fatalf("field %q must be stripped for codex oauth", field)
		}
	}
	includes, _ := gotBody["include"].([]any)
	found := false
	for _, item := range includes {
		if item == constant.OAuthCodexReasoningEncryptedInclude {
			found = true
		}
	}
	if !found {
		t.Fatalf("include must contain %q, got %#v", constant.OAuthCodexReasoningEncryptedInclude, gotBody["include"])
	}
	reasoning, _ := gotBody["reasoning"].(map[string]any)
	if reasoning["effort"] != enum.ReasoningEffortMedium || reasoning["summary"] != enum.ResponseReasoningSummaryAuto {
		t.Fatalf("reasoning = %#v, want effort 保留 + summary auto", gotBody["reasoning"])
	}
}

// TestCodexOAuthReasoningSummary 回归：Codex 上游只在请求带 reasoning.summary 时才回推理摘要，
// 缺失会导致 Chat 兼容路由拿不到 reasoning_content。
func TestCodexOAuthReasoningSummary(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		body        string
		wantSummary any // nil 表示不应出现 summary
	}{
		{"无 reasoning 时补齐", `{"model":"gpt-5-codex","input":"hi"}`, enum.ResponseReasoningSummaryAuto},
		{"仅 effort 时补 summary", `{"model":"gpt-5-codex","input":"hi","reasoning":{"effort":"high"}}`, enum.ResponseReasoningSummaryAuto},
		{"客户端指定 summary 保留", `{"model":"gpt-5-codex","input":"hi","reasoning":{"summary":"detailed"}}`, enum.ResponseReasoningSummaryDetailed},
		{"effort=none 不补", `{"model":"gpt-5-codex","input":"hi","reasoning":{"effort":"none"}}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotBody := captureCodexUpstreamBody(t, []byte(tc.body))
			reasoning, ok := gotBody["reasoning"].(map[string]any)
			if !ok {
				t.Fatalf("reasoning must always be sent, got %#v", gotBody["reasoning"])
			}
			if got := reasoning["summary"]; got != tc.wantSummary {
				t.Fatalf("reasoning.summary = %#v, want %#v", got, tc.wantSummary)
			}
			includes, _ := gotBody["include"].([]any)
			if len(includes) != 1 || includes[0] != constant.OAuthCodexReasoningEncryptedInclude {
				t.Fatalf("include = %#v, want [%q]", gotBody["include"], constant.OAuthCodexReasoningEncryptedInclude)
			}
		})
	}
}

// captureCodexUpstreamBody 经 Codex OAuth 端点转发 body，返回上游实际收到的请求体。
func captureCodexUpstreamBody(t *testing.T, body []byte) map[string]any {
	t.Helper()

	var gotBody map[string]any // 测试内局部容器
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) //nolint:errcheck // 测试辅助读取
		_ = sonic.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", constant.HTTPContentTypeEventStream)
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer mock.Close()

	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	ep := vo.NewUpstreamEndpointFromCredential("gpt-5-codex", "codex-token-2", mock.URL, enum.EndpointAuthOAuthOpenAI, "acc-1", "oauth:10")
	stream, err := proxy.OpenCreateResponseStream(t.Context(), ep, body)
	if err != nil {
		t.Fatalf("open response stream: %v", err)
	}
	_, _ = io.Copy(io.Discard, stream) //nolint:errcheck // 读尽以便服务端记录完成
	_ = stream.Close()                 //nolint:errcheck // 测试辅助关闭
	return gotBody
}

// TestCodexOAuthUpstreamBodyStable 回归：OAuth body 改写后重序列化必须字节稳定，
// 否则 tools.parameters.properties 顺序随机，上游 prompt cache 永远 miss。
func TestCodexOAuthUpstreamBodyStable(t *testing.T) {
	t.Parallel()

	var bodies []string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) //nolint:errcheck // 测试辅助读取
		bodies = append(bodies, string(raw))
		w.Header().Set("Content-Type", constant.HTTPContentTypeEventStream)
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer mock.Close()

	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	ep := vo.NewUpstreamEndpointFromCredential("gpt-5-codex", "codex-token-1", mock.URL, enum.EndpointAuthOAuthOpenAI, "acc-1", "oauth:9")
	body := []byte(`{"model":"gpt-5-codex","input":"hi","tools":[{"type":"function","name":"shell","parameters":{"type":"object","properties":{"command":{"type":"string"},"workdir":{"type":"string"},"timeout_ms":{"type":"number"},"justification":{"type":"string"},"sandbox":{"type":"boolean"}}}}]}`)
	for range 20 {
		stream, err := proxy.OpenCreateResponseStream(t.Context(), ep, body)
		if err != nil {
			t.Fatalf("open response stream: %v", err)
		}
		_, _ = io.Copy(io.Discard, stream) //nolint:errcheck // 读尽以便服务端记录完成
		_ = stream.Close()                 //nolint:errcheck // 测试辅助关闭
	}
	for i, got := range bodies {
		if got != bodies[0] {
			t.Fatalf("upstream body #%d drifted\nfirst: %s\ngot:   %s", i, bodies[0], got)
		}
	}
}

// TestCodexOAuthPromptCacheKey 回归：Chat 兼容路由的客户端不带 prompt_cache_key / session_id，
// ChatGPT 后端无法做缓存路由，cached_tokens 基本为 0。缺失时按「账号 + 首条 user 文本」
// 派生稳定值并补 session_id 头；客户端已带则原样保留。
func TestCodexOAuthPromptCacheKey(t *testing.T) {
	t.Parallel()

	turn1 := []byte(`{"model":"gpt-5-codex","instructions":"sys","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"fix the bug"}]}]}`)
	turn2 := []byte(`{"model":"gpt-5-codex","instructions":"sys","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"fix the bug"}]},{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":"ok"}]}`)
	other := []byte(`{"model":"gpt-5-codex","input":"another session"}`)
	client := []byte(`{"model":"gpt-5-codex","input":"hi","prompt_cache_key":"client-key"}`)

	key1, header1 := captureCodexCacheKey(t, turn1)
	key2, header2 := captureCodexCacheKey(t, turn2)
	keyOther, _ := captureCodexCacheKey(t, other)
	keyClient, headerClient := captureCodexCacheKey(t, client)

	if key1 == "" || key1 != key2 {
		t.Fatalf("prompt_cache_key must be derived and stable across turns: %q vs %q", key1, key2)
	}
	if header1 != key1 || header2 != key2 {
		t.Fatalf("session_id header must mirror prompt_cache_key: header=%q/%q key=%q", header1, header2, key1)
	}
	if keyOther == key1 {
		t.Fatalf("different sessions must not share prompt_cache_key: %q", keyOther)
	}
	if keyClient != "client-key" || headerClient != "client-key" {
		t.Fatalf("client prompt_cache_key must be preserved: key=%q header=%q", keyClient, headerClient)
	}
}

// captureCodexCacheKey 经 Codex OAuth 端点转发 body，返回上游收到的 prompt_cache_key 与 session_id 头。
func captureCodexCacheKey(t *testing.T, body []byte) (key, header string) {
	t.Helper()

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body) //nolint:errcheck // 测试辅助读取
		var got struct {
			PromptCacheKey string `json:"prompt_cache_key"`
		}
		_ = sonic.Unmarshal(raw, &got)
		key, header = got.PromptCacheKey, r.Header.Get(constant.HTTPHeaderCodexSessionID)
		w.Header().Set("Content-Type", constant.HTTPContentTypeEventStream)
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
	}))
	defer mock.Close()

	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	ep := vo.NewUpstreamEndpointFromCredential("gpt-5-codex", "codex-token-3", mock.URL, enum.EndpointAuthOAuthOpenAI, "acc-1", "oauth:11")
	stream, err := proxy.OpenCreateResponseStream(t.Context(), ep, body)
	if err != nil {
		t.Fatalf("open response stream: %v", err)
	}
	_, _ = io.Copy(io.Discard, stream) //nolint:errcheck // 读尽以便服务端记录完成
	_ = stream.Close()                 //nolint:errcheck // 测试辅助关闭
	return key, header
}
