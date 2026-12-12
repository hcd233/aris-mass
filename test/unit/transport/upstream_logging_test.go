package transport_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

func TestUpstreamLogCorrelatesRetryAndSummarizesProviderError(t *testing.T) {
	t.Parallel()

	var sent atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Request-Id", "provider-request-1")
		if sent.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","code":429003,"param":"reasoning.effort","message":"private-provider-response"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"complete","choices":[]}`))
	}))
	t.Cleanup(upstream.Close)

	traceID := uuid.NewString()
	ctx := context.WithValue(t.Context(), constant.CtxKeyTraceID, traceID)
	ctx = context.WithValue(ctx, constant.CtxKeyEndpointAttempt, uint(2))
	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	_, err := proxy.ForwardChatCompletion(ctx, vo.UpstreamEndpoint{BaseURL: upstream.URL, Model: "test-model", APIKey: "private-provider-key"},
		[]byte(`{"model":"test-model","messages":[{"content":"private-user-prompt"}],"reasoning":{"effort":"none"}}`))
	if err != nil {
		t.Fatal(err)
	}

	logs, err := os.ReadFile(filepath.Join(config.LogDirPath, constant.LogInfoFileName))
	if err != nil {
		t.Fatal(err)
	}
	var entries []string
	for entry := range strings.SplitSeq(string(logs), "\n") {
		if strings.Contains(entry, traceID) {
			entries = append(entries, entry)
		}
	}
	if len(entries) != 5 {
		t.Fatalf("expected two sends, two results and one retry, got %v", entries)
	}
	checks := [][]string{
		{`"event":"llm.upstream.request"`, `"upstreamAttempt":1`, `"reasoningEffort":"none"`},
		{`"event":"llm.upstream.result"`, `"upstreamAttempt":1`, `"upstreamStatusCode":429`, `"upstreamErrorCode":"429003"`, `"upstreamErrorParam":"reasoning.effort"`, `"upstreamRequestID":"provider-request-1"`},
		{`"event":"llm.upstream.retry"`, `"upstreamAttempt":1`},
		{`"event":"llm.upstream.request"`, `"upstreamAttempt":2`},
		{`"event":"llm.upstream.result"`, `"upstreamAttempt":2`, `"upstreamStatusCode":200`},
	}
	for i, entry := range entries {
		if strings.Contains(entry, "private-") || !strings.Contains(entry, `"endpointAttempt":2`) {
			t.Fatalf("unexpected log line %s", entry)
		}
		for _, field := range checks[i] {
			if !strings.Contains(entry, field) {
				t.Fatalf("log %d missing %s: %s", i, field, entry)
			}
		}
	}
}

// longJSONBody 构造长度至少 n 的合法 JSON 请求体，内容包含用于泄漏检查的标记。
func longJSONBody(n int, marker string) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"test-model","messages":[{"role":"user","content":"`)
	for b.Len() < n {
		b.WriteString(marker)
		b.WriteString(" please keep this conversation context for the summary. ")
	}
	b.WriteString(`"}]}`)
	return []byte(b.String())
}

// TestUpstreamLogRecordsCompressionWithoutBody 验证压缩日志只包含白名单摘要：
// 编码方式、原始/发送字节与耗时，不记录原文或压缩后的字节。
//
//nolint:paralleltest // 修改进程级配置与压缩策略
func TestUpstreamLogRecordsCompressionWithoutBody(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"complete","choices":[]}`))
	}))
	t.Cleanup(upstream.Close)

	origGzip, origZstd := config.UpstreamGzipRequestURLs, config.UpstreamZstdRequestURLs
	t.Cleanup(func() {
		config.UpstreamGzipRequestURLs, config.UpstreamZstdRequestURLs = origGzip, origZstd
		if err := transport.InitRequestCompression(); err != nil {
			t.Fatalf("restore compression config: %v", err)
		}
	})
	config.UpstreamGzipRequestURLs = []string{upstream.URL + constant.UpstreamPathOpenAIChatCompletions}
	config.UpstreamZstdRequestURLs = nil
	if err := transport.InitRequestCompression(); err != nil {
		t.Fatalf("init compression config: %v", err)
	}

	const marker = "private-compressed-payload"
	body := longJSONBody(constant.RequestCompressionMinBodyBytes+1, marker)
	traceID := uuid.NewString()
	ctx := context.WithValue(t.Context(), constant.CtxKeyTraceID, traceID)
	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	if _, err := proxy.ForwardChatCompletion(ctx, vo.UpstreamEndpoint{BaseURL: upstream.URL, Model: "test-model", APIKey: "private-provider-key"}, body); err != nil {
		t.Fatal(err)
	}

	logs, err := os.ReadFile(filepath.Join(config.LogDirPath, constant.LogInfoFileName))
	if err != nil {
		t.Fatal(err)
	}
	var requestEntry string
	for entry := range strings.SplitSeq(string(logs), "\n") {
		if !strings.Contains(entry, traceID) {
			continue
		}
		if strings.Contains(entry, `"event":"llm.upstream.request"`) {
			requestEntry = entry
		}
	}
	if requestEntry == "" {
		t.Fatal("missing upstream request log entry")
	}
	if strings.Contains(requestEntry, marker) {
		t.Fatalf("compression log leaked request body: %s", requestEntry)
	}
	checks := []string{
		`"requestEncoding":"gzip"`,
		`"requestCompressionSkip":""`,
		`"requestOriginalBytes":` + strconv.Itoa(len(body)),
	}
	for _, field := range checks {
		if !strings.Contains(requestEntry, field) {
			t.Fatalf("log missing %s: %s", field, requestEntry)
		}
	}
	sentBytes := parseLogInt(t, requestEntry, "requestSentBytes")
	if sentBytes <= 0 || sentBytes >= len(body) {
		t.Fatalf("requestSentBytes = %d, original = %d", sentBytes, len(body))
	}
	if parseLogInt(t, requestEntry, "requestEncodeMicros") < 0 {
		t.Fatalf("requestEncodeMicros must be non-negative: %s", requestEntry)
	}
}

// parseLogInt 从单行日志中提取整数字段。
func parseLogInt(t *testing.T, entry, field string) int {
	t.Helper()
	prefix := `"` + field + `":`
	index := strings.Index(entry, prefix)
	if index < 0 {
		t.Fatalf("log missing %s: %s", field, entry)
	}
	rest := entry[index+len(prefix):]
	end := strings.IndexAny(rest, ",}")
	value, err := strconv.Atoi(rest[:end])
	if err != nil {
		t.Fatalf("parse %s: %v", field, err)
	}
	return value
}
