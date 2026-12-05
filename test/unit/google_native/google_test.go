package google_native_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

var initProxyClient = sync.OnceFunc(httpclient.InitHTTPClient)

func newProxy() usecase.GoogleProxyPort {
	initProxyClient()
	return transport.NewGoogleProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
}

func TestTransportUsesOnlyEndpointKeyAndNeverFollowsRedirect(t *testing.T) {
	t.Parallel()
	var redirected atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Add(1) }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RequestURI() != "/version/interactions" {
			t.Errorf("unexpected target: %s %s", r.Method, r.URL)
		}
		if r.Header.Get("x-goog-api-key") != "upstream-test" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Error("wrong outbound credentials")
		}
		w.Header().Set("Location", other.URL)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusTemporaryRedirect)
		_, _ = io.WriteString(w, `{"native":true}`)
	}))
	defer server.Close()
	ctx := context.WithValue(t.Context(), constant.CtxKeyPassthroughHeaders, map[string]string{"Authorization": "Bearer gateway-test", "x-api-key": "gateway-test", "x-goog-api-key": "gateway-test"})
	ep := vo.UpstreamEndpoint{BaseURL: server.URL + "/version/", Model: "real-1.0", APIKey: "upstream-test", AuthType: enum.EndpointAuthAPIKey}
	relay, err := newProxy().ForwardInteraction(ctx, ep, []byte(`{"model":"real-1.0"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Body.Close()
	body, err := io.ReadAll(relay.Body)
	if err != nil {
		t.Fatal(err)
	}
	if redirected.Load() != 0 || relay.Status != 307 || relay.ContentType != "application/problem+json" || string(body) != `{"native":true}` {
		t.Fatalf("redirected=%d status=%d type=%s body=%q", redirected.Load(), relay.Status, relay.ContentType, body)
	}
}

func TestTransportStreamImmediateAndCancellable(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	prefix := ": first\r\n\r\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, prefix)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ep := vo.UpstreamEndpoint{BaseURL: server.URL, Model: "real", APIKey: "test", AuthType: enum.EndpointAuthAPIKey}
	relay, err := newProxy().ForwardInteraction(ctx, ep, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Body.Close()
	got := make([]byte, len(prefix))
	if _, err := io.ReadFull(relay.Body, got); err != nil || string(got) != prefix {
		t.Fatalf("got=%q err=%v", got, err)
	}
	cancel()
	_, err = relay.Body.Read(got)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read: %v", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("upstream not canceled")
	}
}

func TestUnsupportedRequestsNeverReachResolver(t *testing.T) {
	t.Parallel()
	u := usecase.NewGoogleNative(nil, nil, nil, nil)
	for _, body := range []string{
		`{"agent":"agent-1","input":"x"}`,
		`{"model":"a","previous_interaction_id":"another-user"}`,
		`{"model":"a","continuationToken":"other"}`,
		`{"model":"a","webhook_config":{"uris":["example"]}}`,
		`{"model":"a","environment":"someone-elses"}`,
		`{"model":"a","background":true}`,
		`{"model":"a","background":"true"}`,
		`{"model":"a","agent_config":{}}`,
		`{"model":"a","tools":[{"type":"file_search","file_search_store_names":["fileSearchStores/example"]}]}`,
		`[]`,
	} {
		_, err := u.CreateInteraction(t.Context(), []byte(body))
		if !errors.Is(err, ierr.ErrBadRequest) {
			t.Errorf("body=%s err=%v", body, err)
		}
	}
	for _, body := range []string{
		`{"generateContentRequest":{"model":"models/someone-else"}}`,
		`{"generate_content_request":{"model":"models/someone-else"}}`,
		`{"generateContentRequest":{"model":"models/a","cachedContent":"cachedContents/other"}}`,
	} {
		_, err := u.CountGoogleTokens(t.Context(), "a", []byte(body))
		if !errors.Is(err, ierr.ErrBadRequest) {
			t.Errorf("count body=%s err=%v", body, err)
		}
	}
}
