package httpclient_redirect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
)

// TestInitHTTPClient_DoesNotFollowRedirects 共享上游客户端不得跟随 3xx：
// 否则经 urlguard 校验的 baseURL 可被重定向到内网/元数据地址，且跨域重定向会带走鉴权头。
func TestInitHTTPClient_DoesNotFollowRedirects(t *testing.T) {
	t.Parallel()
	httpclient.InitHTTPClient()

	var followed atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		followed.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{}, target.URL, http.StatusFound)
	}))
	t.Cleanup(redirector.Close)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, redirector.URL, http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("X-Api-Key", "upstream-secret")

	resp, err := httpclient.GetHTTPClient().Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302 (redirect must not be followed)", resp.StatusCode)
	}
	if followed.Load() != 0 {
		t.Fatalf("redirect target was requested %d times, want 0", followed.Load())
	}
}
