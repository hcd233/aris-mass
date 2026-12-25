// Package endpoint_fallback 验证跨端点 fallback：首候选上游 5xx → 自动切换次候选成功。
//
// 环境变量：
//   - BASE_URL     API 根地址（必填）
//   - ADMIN_TOKEN  管理员 JWT（必填）
//
// 假上游由本地 httptest 提供；启用 URL 防护的隔离服务需通过 E2E_UPSTREAM_HOST 同端口访问测试入口。
// 用例会真实创建/删除 endpoint 与 model，经 e2eguard 拒绝误打生产。
package endpoint_fallback

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/test/e2e/e2eguard"
	"github.com/hcd233/aris-mass/test/e2e/proxyfixture"
)

func mustE2EEnv(t *testing.T) (baseURL, adminToken string) {
	t.Helper()
	baseURL = os.Getenv("BASE_URL")
	adminToken = os.Getenv("ADMIN_TOKEN")
	if baseURL == "" || adminToken == "" {
		t.Skip("BASE_URL and ADMIN_TOKEN are required for e2e test")
	}
	e2eguard.GuardLiveTarget(t, baseURL)
	return strings.TrimRight(baseURL, "/"), adminToken
}

// TestEndpointFallback 首候选 5xx 后才允许次候选成功。
func TestEndpointFallback(t *testing.T) {
	t.Parallel()
	baseURL, adminToken := mustE2EEnv(t)
	admin := proxyfixture.Client{BaseURL: baseURL, Token: adminToken}

	// 假上游 1：永远 500；假上游 2：正常 JSON completion
	var badCalled atomic.Bool
	badUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		badCalled.Store(true)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
	}))
	t.Cleanup(badUpstream.Close)
	goodUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !badCalled.Load() {
			t.Error("good upstream called before bad upstream")
		}
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-fallback","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(goodUpstream.Close)

	suffix := strings.ToLower(rand.Text())
	alias := "fallback-alias-" + suffix
	admin.CreateRoute(t, proxyfixture.Route{Alias: alias, Upstream: badUpstream, Priority: 0})
	admin.CreateRoute(t, proxyfixture.Route{Alias: alias, Upstream: goodUpstream, Priority: 1})

	key := admin.CreateAPIKey(t, "fallback-key-"+suffix)
	proxy := proxyfixture.Client{BaseURL: baseURL, Token: key}
	proxy.Chat(t, "/api/openai/v1/chat/completions", alias, "chatcmpl-fallback", 0)
	if !badCalled.Load() {
		t.Fatal("request did not exercise fallback")
	}
}
