// Package upstream_compression E2E 验证上游 JSON 请求体 gzip/zstd 压缩接入发送路径后的行为：
// 目标匹配、OAuth 改写后压缩、同端点重试复用、切换端点重新匹配、重定向零请求、415 只发一次、
// 取消不发送与 SSE 中断。上游以本地 HTTPS httptest 模拟，不访问任何生产账号。
package upstream_compression

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

// TestMain 初始化共享 HTTP 客户端，并信任本地自签名上游证书。
// 仅作用于本测试进程，不影响生产 TLS 校验配置。
func TestMain(m *testing.M) {
	httpclient.InitHTTPClient()
	if tr, ok := httpclient.GetHTTPClient().Transport.(*http.Transport); ok {
		tr.TLSClientConfig = &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, //nolint:gosec // 本地 httptest 自签名证书
		}
	}
	// 缩短退避并关闭熔断/bulkhead，避免测试等待与并发干扰。
	config.UpstreamRetryMaxAttempts = 1
	config.UpstreamRetryInitialBackoff = 10 * time.Millisecond
	config.UpstreamRetryMaxBackoff = 20 * time.Millisecond
	config.UpstreamRetryJitterFactor = 0
	config.UpstreamCircuitEnabled = false
	config.UpstreamBulkheadEnabled = false
	os.Exit(m.Run())
}

type capturedRequest struct {
	Method          string
	Path            string
	ContentEncoding string
	ContentLength   int64
	Authorization   string
	Body            []byte
}

type upstreamStub struct {
	server *httptest.Server
	mu     sync.Mutex
	reqs   []capturedRequest
}

func newUpstreamStub(t *testing.T, respond func(w http.ResponseWriter, r *http.Request, body []byte)) *upstreamStub {
	t.Helper()
	stub := &upstreamStub{}
	stub.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upstream request body: %v", err)
			return
		}
		stub.mu.Lock()
		stub.reqs = append(stub.reqs, capturedRequest{
			Method:          r.Method,
			Path:            r.URL.Path,
			ContentEncoding: r.Header.Get(constant.HTTPHeaderContentEncoding),
			ContentLength:   r.ContentLength,
			Authorization:   r.Header.Get(constant.HTTPHeaderAuthorization),
			Body:            bytes.Clone(body),
		})
		stub.mu.Unlock()
		respond(w, r, body)
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *upstreamStub) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.reqs)
}

func (s *upstreamStub) request(t *testing.T, index int) capturedRequest {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.reqs) {
		t.Fatalf("request #%d missing, got %d requests", index, len(s.reqs))
	}
	return s.reqs[index]
}

func (s *upstreamStub) last(t *testing.T) capturedRequest {
	t.Helper()
	return s.request(t, s.calls()-1)
}

const (
	okChatBody = `{"id":"1","object":"chat.completion","model":"gpt-4o-mini","choices":[]}`
	okSSEBody  = "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-4o-mini\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n"
	okAnyBody  = `{"id":"resp_1","object":"response"}`
)

func okJSON(w http.ResponseWriter) {
	w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	_, _ = w.Write([]byte(okChatBody))
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile("./fixtures/requests/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

func setupCompression(t *testing.T, gzipURLs, zstdURLs []string) {
	t.Helper()
	config.UpstreamGzipRequestURLs = gzipURLs
	config.UpstreamZstdRequestURLs = zstdURLs
	if err := transport.InitRequestCompression(); err != nil {
		t.Fatalf("init request compression: %v", err)
	}
	t.Cleanup(func() {
		config.UpstreamGzipRequestURLs = nil
		config.UpstreamZstdRequestURLs = nil
		if err := transport.InitRequestCompression(); err != nil {
			t.Fatalf("reset request compression: %v", err)
		}
	})
}

func newOpenAIProxy() usecase.OpenAIProxyPort {
	return transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
}

func newAnthropicProxy() usecase.AnthropicProxyPort {
	return transport.NewAnthropicProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
}

func decodeBody(t *testing.T, encoding string, body []byte) []byte {
	t.Helper()
	switch encoding {
	case constant.RequestCompressionEncodingGzip:
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer func() { _ = reader.Close() }()
		decoded, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("gzip read: %v", err)
		}
		return decoded
	case constant.RequestCompressionEncodingZstd:
		decoder, err := zstd.NewReader(nil)
		if err != nil {
			t.Fatalf("zstd reader: %v", err)
		}
		defer decoder.Close()
		decoded, err := decoder.DecodeAll(body, nil)
		if err != nil {
			t.Fatalf("zstd decode: %v", err)
		}
		return decoded
	default:
		t.Fatalf("unexpected content encoding %q", encoding)
		return nil
	}
}

// TestAPIKeyGzipNonStream 验证 API Key 非流式请求按目标启用 gzip，且解压后与未压缩基线逐字节一致。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestAPIKeyGzipNonStream(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { okJSON(w) })
	target := stub.server.URL + constant.UpstreamPathOpenAIChatCompletions
	ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	proxy := newOpenAIProxy()

	if _, err := proxy.ForwardChatCompletion(t.Context(), ep, body); err != nil {
		t.Fatalf("baseline request: %v", err)
	}
	baseline := stub.last(t)
	if baseline.ContentEncoding != "" {
		t.Fatalf("baseline content encoding = %q, want empty", baseline.ContentEncoding)
	}
	if !bytes.Equal(baseline.Body, body) {
		t.Fatal("baseline upstream body differs from fixture")
	}

	setupCompression(t, []string{target}, nil)
	if _, err := proxy.ForwardChatCompletion(t.Context(), ep, body); err != nil {
		t.Fatalf("compressed request: %v", err)
	}
	compressed := stub.last(t)
	if compressed.ContentEncoding != constant.RequestCompressionEncodingGzip {
		t.Fatalf("content encoding = %q, want gzip", compressed.ContentEncoding)
	}
	if compressed.ContentLength != int64(len(compressed.Body)) {
		t.Fatalf("content length = %d, raw body = %d", compressed.ContentLength, len(compressed.Body))
	}
	if len(compressed.Body) >= len(baseline.Body) {
		t.Fatalf("compressed body %d not smaller than baseline %d", len(compressed.Body), len(baseline.Body))
	}
	if decoded := decodeBody(t, compressed.ContentEncoding, compressed.Body); !bytes.Equal(decoded, baseline.Body) {
		t.Fatal("decompressed body differs from uncompressed baseline")
	}
	if calls := stub.calls(); calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

// TestZstdAndUnconfiguredTarget 验证 zstd 目标压缩、未配置目标保持原文，并覆盖端点切换后的重新匹配。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestZstdAndUnconfiguredTarget(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	gzipStub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { okJSON(w) })
	zstdStub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { okJSON(w) })

	setupCompression(t,
		[]string{gzipStub.server.URL + constant.UpstreamPathOpenAIChatCompletions},
		[]string{zstdStub.server.URL + constant.UpstreamPathOpenAIChatCompletions},
	)
	proxy := newOpenAIProxy()
	for _, stub := range []*upstreamStub{gzipStub, zstdStub} {
		ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
		if _, err := proxy.ForwardChatCompletion(t.Context(), ep, body); err != nil {
			t.Fatalf("request to %s: %v", stub.server.URL, err)
		}
	}

	if got := gzipStub.last(t); got.ContentEncoding != constant.RequestCompressionEncodingGzip {
		t.Fatalf("gzip target content encoding = %q", got.ContentEncoding)
	}
	zstdReq := zstdStub.last(t)
	if zstdReq.ContentEncoding != constant.RequestCompressionEncodingZstd {
		t.Fatalf("zstd target content encoding = %q", zstdReq.ContentEncoding)
	}
	if decoded := decodeBody(t, zstdReq.ContentEncoding, zstdReq.Body); !bytes.Equal(decoded, body) {
		t.Fatal("zstd decompressed body differs from fixture")
	}

	// 未命中清单的目标（同 URL 仅切换 path）必须发送原始 JSON 且不带压缩头。
	rawTargetStub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { okJSON(w) })
	rawEp := vo.UpstreamEndpoint{BaseURL: rawTargetStub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	if _, err := proxy.ForwardCreateResponse(t.Context(), rawEp, body); err != nil {
		t.Fatalf("unconfigured target: %v", err)
	}
	rawReq := rawTargetStub.last(t)
	if rawReq.ContentEncoding != "" {
		t.Fatalf("unconfigured target content encoding = %q, want empty", rawReq.ContentEncoding)
	}
	if !bytes.Equal(rawReq.Body, body) {
		t.Fatal("unconfigured target body must stay raw")
	}
}

// TestRetryReusesCompressedBody 验证同端点重试复用同一份压缩结果，每次重试都发送可解压的独立请求体。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestRetryReusesCompressedBody(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	var attempts int
	var mu sync.Mutex
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		mu.Lock()
		attempts++
		first := attempts == 1
		mu.Unlock()
		if first {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"busy"}`))
			return
		}
		okJSON(w)
	})
	setupCompression(t, []string{stub.server.URL + constant.UpstreamPathOpenAIChatCompletions}, nil)
	ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	if _, err := newOpenAIProxy().ForwardChatCompletion(t.Context(), ep, body); err != nil {
		t.Fatalf("request after retry: %v", err)
	}
	if calls := stub.calls(); calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	first := stub.request(t, 0)
	second := stub.request(t, 1)
	for i, req := range []capturedRequest{first, second} {
		if req.ContentEncoding != constant.RequestCompressionEncodingGzip {
			t.Fatalf("attempt %d content encoding = %q", i+1, req.ContentEncoding)
		}
		if !bytes.Equal(decodeBody(t, req.ContentEncoding, req.Body), body) {
			t.Fatalf("attempt %d decompressed body differs from fixture", i+1)
		}
	}
	if !bytes.Equal(first.Body, second.Body) {
		t.Fatal("same endpoint retries must reuse the same compressed bytes")
	}
}

// TestOAuthCodexRewriteCompressed 验证在 OAuth 改写后的最终字节上压缩，且与未压缩路径完全一致。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestOAuthCodexRewriteCompressed(t *testing.T) {
	body := readFixture(t, "long_responses.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		_, _ = w.Write([]byte(okAnyBody))
	})
	ep := vo.UpstreamEndpoint{ //nolint:gosec // 测试假凭据
		BaseURL:        stub.server.URL,
		Model:          "gpt-5",
		APIKey:         "oauth-token",
		AuthType:       enum.EndpointAuthOAuthOpenAI,
		OAuthAccountID: "account-1",
		StableKey:      "oauth:1",
	}
	proxy := newOpenAIProxy()

	if _, err := proxy.ForwardCreateResponse(t.Context(), ep, body); err != nil {
		t.Fatalf("baseline oauth request: %v", err)
	}
	baseline := stub.last(t)
	if baseline.ContentEncoding != "" {
		t.Fatalf("baseline content encoding = %q", baseline.ContentEncoding)
	}
	if !strings.Contains(string(baseline.Body), `"store":false`) {
		t.Fatalf("oauth transform not applied: %s", baseline.Body)
	}

	setupCompression(t, []string{stub.server.URL + constant.UpstreamPathOpenAIResponses}, nil)
	if _, err := proxy.ForwardCreateResponse(t.Context(), ep, body); err != nil {
		t.Fatalf("compressed oauth request: %v", err)
	}
	compressed := stub.last(t)
	if compressed.ContentEncoding != constant.RequestCompressionEncodingGzip {
		t.Fatalf("content encoding = %q, want gzip", compressed.ContentEncoding)
	}
	if compressed.Authorization != constant.HTTPAuthBearerPrefix+"oauth-token" {
		t.Fatalf("authorization = %q", compressed.Authorization)
	}
	if decoded := decodeBody(t, compressed.ContentEncoding, compressed.Body); !bytes.Equal(decoded, baseline.Body) {
		t.Fatal("compressed oauth body must equal the uncompressed transformed body")
	}
}

// TestOAuthAnthropicRewriteCompressed 验证 Anthropic OAuth body 特化后的压缩结果与未压缩路径一致。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestOAuthAnthropicRewriteCompressed(t *testing.T) {
	body := readFixture(t, "long_anthropic.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"usage":{"input_tokens":1,"output_tokens":1}}`))
	})
	ep := vo.UpstreamEndpoint{ //nolint:gosec // 测试假凭据
		BaseURL:        stub.server.URL,
		Model:          "claude-sonnet-4-5",
		APIKey:         "oauth-token",
		AuthType:       enum.EndpointAuthOAuthAnthropic,
		OAuthAccountID: "account-1",
		StableKey:      "oauth:2",
	}
	proxy := newAnthropicProxy()
	readStream := func() []byte {
		t.Helper()
		stream, err := proxy.OpenCreateMessageStream(t.Context(), ep, body)
		if err != nil {
			t.Fatalf("open message stream: %v", err)
		}
		defer func() { _ = stream.Close() }()
		if _, err := io.ReadAll(stream); err != nil {
			t.Fatalf("read message stream: %v", err)
		}
		return stub.last(t).Body
	}

	baseline := readStream()
	if stub.last(t).ContentEncoding != "" {
		t.Fatalf("baseline content encoding = %q", stub.last(t).ContentEncoding)
	}
	if !strings.Contains(string(baseline), "Claude Code") {
		t.Fatalf("anthropic oauth transform not applied: %s", baseline[:min(len(baseline), 200)])
	}

	setupCompression(t, nil, []string{stub.server.URL + constant.UpstreamPathAnthropicMessages})
	compressedBody := readStream()
	compressedReq := stub.last(t)
	if compressedReq.ContentEncoding != constant.RequestCompressionEncodingZstd {
		t.Fatalf("content encoding = %q, want zstd", compressedReq.ContentEncoding)
	}
	if decoded := decodeBody(t, compressedReq.ContentEncoding, compressedBody); !bytes.Equal(decoded, baseline) {
		t.Fatal("compressed anthropic body must equal the uncompressed transformed body")
	}
}

// TestStreamingResponseWithCompressedRequest 验证压缩请求不影响流式响应读取。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestStreamingResponseWithCompressedRequest(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeEventStream)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(okSSEBody))
	})
	setupCompression(t, []string{stub.server.URL + constant.UpstreamPathOpenAIChatCompletions}, nil)
	ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	stream, err := newOpenAIProxy().OpenChatCompletionStream(t.Context(), ep, body)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer func() { _ = stream.Close() }()
	respBody, err := io.ReadAll(stream)
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if !strings.Contains(string(respBody), "[DONE]") {
		t.Fatalf("stream body = %s", respBody)
	}
	req := stub.last(t)
	if req.ContentEncoding != constant.RequestCompressionEncodingGzip {
		t.Fatalf("content encoding = %q", req.ContentEncoding)
	}
	if !bytes.Equal(decodeBody(t, req.ContentEncoding, req.Body), body) {
		t.Fatal("stream request body differs from fixture")
	}
}

// TestRedirectNotFollowedForCompressedRequest 验证压缩请求不跟随 307/308，重定向目标零请求。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestRedirectNotFollowedForCompressedRequest(t *testing.T) {
	//nolint:paralleltest // 共享进程级压缩策略与配置
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			body := readFixture(t, "long_chat.json")
			redirectTarget := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { okJSON(w) })
			source := newUpstreamStub(t, func(w http.ResponseWriter, r *http.Request, _ []byte) {
				http.Redirect(w, r, redirectTarget.server.URL+constant.UpstreamPathOpenAIChatCompletions, status)
			})
			setupCompression(t, []string{source.server.URL + constant.UpstreamPathOpenAIChatCompletions}, nil)
			ep := vo.UpstreamEndpoint{BaseURL: source.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
			if _, err := newOpenAIProxy().ForwardChatCompletion(t.Context(), ep, body); err == nil {
				t.Fatal("redirect response must surface as an upstream error")
			}
			if calls := source.calls(); calls != 1 {
				t.Fatalf("source calls = %d, want 1", calls)
			}
			if calls := redirectTarget.calls(); calls != 0 {
				t.Fatalf("redirect target calls = %d, want 0", calls)
			}
		})
	}
}

// TestUnsupportedMediaTypeSentOnce 验证 415 不触发换原文重发，压缩请求只发送一次。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestUnsupportedMediaTypeSentOnce(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		w.WriteHeader(http.StatusUnsupportedMediaType)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"unsupported content encoding"}}`))
	})
	setupCompression(t, []string{stub.server.URL + constant.UpstreamPathOpenAIChatCompletions}, nil)
	ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	if _, err := newOpenAIProxy().ForwardChatCompletion(t.Context(), ep, body); err == nil {
		t.Fatal("415 must surface as an upstream error")
	}
	if calls := stub.calls(); calls != 1 {
		t.Fatalf("calls = %d, want exactly 1", calls)
	}
	if got := stub.request(t, 0).ContentEncoding; got != constant.RequestCompressionEncodingGzip {
		t.Fatalf("content encoding = %q", got)
	}
}

// TestCanceledRequestNotSent 验证取消后的请求不会到达上游。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestCanceledRequestNotSent(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { okJSON(w) })
	setupCompression(t, []string{stub.server.URL + constant.UpstreamPathOpenAIChatCompletions}, nil)
	ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := newOpenAIProxy().ForwardChatCompletion(ctx, ep, body); err == nil {
		t.Fatal("canceled request must fail")
	}
	if calls := stub.calls(); calls != 0 {
		t.Fatalf("canceled request reached upstream %d times", calls)
	}
}

// TestSSEInterruptPropagates 验证压缩请求下上游 SSE 中断仍向调用方返回读取错误。
//
//nolint:paralleltest // 共享进程级压缩策略与配置
func TestSSEInterruptPropagates(t *testing.T) {
	body := readFixture(t, "long_chat.json")
	stub := newUpstreamStub(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeEventStream)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: {\"id\":\"1\"}\n\n"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		if hijacker, ok := w.(http.Hijacker); ok {
			conn, _, err := hijacker.Hijack()
			if err == nil {
				_ = conn.Close()
			}
		}
	})
	setupCompression(t, []string{stub.server.URL + constant.UpstreamPathOpenAIChatCompletions}, nil)
	ep := vo.UpstreamEndpoint{BaseURL: stub.server.URL, Model: "gpt-4o-mini", APIKey: "sk-test"}
	stream, err := newOpenAIProxy().OpenChatCompletionStream(t.Context(), ep, body)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer func() { _ = stream.Close() }()
	if _, err := io.ReadAll(stream); err == nil {
		t.Fatal("interrupted sse must return a read error")
	}
	if calls := stub.calls(); calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
