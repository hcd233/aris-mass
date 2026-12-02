package transport_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

// setSubscriptionGuardConfig 改写订阅信号量与重试相关全局配置，测试结束恢复。
func setSubscriptionGuardConfig(t *testing.T, maxConcurrent int, queueTimeout time.Duration) {
	t.Helper()
	oldEnabled, oldMax, oldQueue := config.UpstreamBulkheadEnabled, config.UpstreamOAuthMaxConcurrent, config.UpstreamOAuthQueueTimeout
	oldAttempts, oldInitial, oldMaxBackoff, oldJitter := config.UpstreamRetryMaxAttempts, config.UpstreamRetryInitialBackoff, config.UpstreamRetryMaxBackoff, config.UpstreamRetryJitterFactor
	t.Cleanup(func() {
		config.UpstreamBulkheadEnabled, config.UpstreamOAuthMaxConcurrent, config.UpstreamOAuthQueueTimeout = oldEnabled, oldMax, oldQueue
		config.UpstreamRetryMaxAttempts, config.UpstreamRetryInitialBackoff, config.UpstreamRetryMaxBackoff, config.UpstreamRetryJitterFactor = oldAttempts, oldInitial, oldMaxBackoff, oldJitter
	})
	config.UpstreamBulkheadEnabled = true
	config.UpstreamOAuthMaxConcurrent = maxConcurrent
	config.UpstreamOAuthQueueTimeout = queueTimeout
	config.UpstreamRetryMaxAttempts = 2
	config.UpstreamRetryInitialBackoff = time.Millisecond
	config.UpstreamRetryMaxBackoff = 2 * time.Millisecond
	config.UpstreamRetryJitterFactor = 0
}

func subscriptionEndpoint(baseURL string, id uint) vo.UpstreamEndpoint {
	return vo.UpstreamEndpoint{Model: "claude-opus-4", BaseURL: baseURL, APIKey: "access", AuthType: enum.EndpointAuthOAuthAnthropic, StableKey: "oauth:x", EndpointID: id}
}

// TestSubscriptionGuardQueuesAndCounts 订阅端点独立信号量：满载时排队，超时返回 BulkheadFullError；
// 在途数随租约释放归零；api_key 端点不计在途。
func TestSubscriptionGuardQueuesAndCounts(t *testing.T) { //nolint:paralleltest // modifies global config
	setSubscriptionGuardConfig(t, 1, 100*time.Millisecond)
	g := transport.NewEndpointGuard(nil)
	sub := subscriptionEndpoint("https://api.anthropic.com/v1", 7)
	ctx := t.Context()

	first, err := g.Allow(ctx, sub)
	if err != nil {
		t.Fatalf("first Allow: %v", err)
	}
	if g.InFlight(7) != 1 || !g.Full(7) {
		t.Fatalf("InFlight = %d Full = %v, want 1 true", g.InFlight(7), g.Full(7))
	}
	if _, err := g.Allow(ctx, sub); !errors.As(err, new(*model.BulkheadFullError)) {
		t.Fatalf("queued Allow err = %v, want BulkheadFullError after queue timeout", err)
	}

	acquired := make(chan error, 1)
	go func() {
		lease, err := g.Allow(context.Background(), sub)
		if err == nil {
			lease.Done(true)
		}
		acquired <- err
	}()
	first.Done(true)
	select {
	case err := <-acquired:
		if err != nil {
			t.Fatalf("waiting Allow after release: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting Allow never acquired")
	}
	if g.InFlight(7) != 0 || g.Full(7) {
		t.Fatalf("after release InFlight = %d Full = %v, want 0 false", g.InFlight(7), g.Full(7))
	}

	api := vo.UpstreamEndpoint{Model: "m", BaseURL: "https://api.example.com", APIKey: "k", AuthType: enum.EndpointAuthAPIKey, EndpointID: 9}
	lease, err := g.Allow(ctx, api)
	if err != nil {
		t.Fatalf("api_key Allow: %v", err)
	}
	if g.InFlight(9) != 0 {
		t.Fatalf("api_key InFlight = %d, want 0", g.InFlight(9))
	}
	lease.Done(true)
}

// TestSubscriptionGuardFullOffWhenBulkheadDisabled 信号量总开关关闭时订阅端点不再判满。
func TestSubscriptionGuardFullOffWhenBulkheadDisabled(t *testing.T) { //nolint:paralleltest // modifies global config
	setSubscriptionGuardConfig(t, 1, 100*time.Millisecond)
	config.UpstreamBulkheadEnabled = false
	g := transport.NewEndpointGuard(nil)
	sub := subscriptionEndpoint("https://api.anthropic.com/v1", 3)
	a, err := g.Allow(t.Context(), sub)
	if err != nil {
		t.Fatalf("Allow: %v", err)
	}
	b, err := g.Allow(t.Context(), sub)
	if err != nil {
		t.Fatalf("second Allow with bulkhead off: %v", err)
	}
	if g.InFlight(3) != 2 || g.Full(3) {
		t.Fatalf("InFlight = %d Full = %v, want 2 false", g.InFlight(3), g.Full(3))
	}
	a.Done(true)
	b.Done(true)
}

// TestSubscription429NotRetriedOnSameAccount 订阅端点的 429 不在同一账号上重试；api_key 端点照旧重试。
func TestSubscription429NotRetriedOnSameAccount(t *testing.T) { //nolint:paralleltest // modifies global config
	setSubscriptionGuardConfig(t, 4, time.Second)
	var hits atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer mock.Close()
	proxy := transport.NewAnthropicProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	body := []byte(`{"model":"claude-opus-4","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`)

	_, err := proxy.ForwardCreateMessage(t.Context(), subscriptionEndpoint(mock.URL, 11), body)
	var upstreamErr *model.UpstreamError
	if !errors.As(err, &upstreamErr) || upstreamErr.StatusCode != http.StatusTooManyRequests || hits.Load() != 1 {
		t.Fatalf("subscription: err = %v hits = %d, want 429 after a single try", err, hits.Load())
	}

	hits.Store(0)
	apiKey := vo.UpstreamEndpoint{Model: "m", BaseURL: mock.URL, APIKey: "k", AuthType: enum.EndpointAuthAPIKey}
	if _, err := proxy.ForwardCreateMessage(t.Context(), apiKey, body); err == nil || hits.Load() != 3 {
		t.Fatalf("api_key: err = %v hits = %d, want 3 tries", err, hits.Load())
	}
}
