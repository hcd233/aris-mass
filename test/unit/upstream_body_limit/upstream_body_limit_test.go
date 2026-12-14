package upstream_body_limit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
)

var initClient = sync.OnceFunc(httpclient.InitHTTPClient)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestOpenAIProxy_RejectsOversizedResponseBody(t *testing.T) {
	t.Parallel()
	initClient()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.CopyN(w, zeroReader{}, constant.MaxUpstreamResponseBytes+1)
	}))
	t.Cleanup(server.Close)

	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	_, err := proxy.ForwardChatCompletion(context.Background(), vo.UpstreamEndpoint{
		Model:   "test-model",
		APIKey:  "test-key",
		BaseURL: server.URL,
	}, []byte(`{}`))
	if err == nil {
		t.Fatal("expected error for oversized upstream response body")
	}
	var connErr *model.UpstreamConnectionError
	if !errors.As(err, &connErr) {
		t.Fatalf("expected UpstreamConnectionError, got %T: %v", err, err)
	}
	if !errors.Is(err, ierr.ErrProxyResponse) {
		t.Fatalf("expected ErrProxyResponse cause, got: %v", err)
	}
}

func TestOpenAIProxy_TruncatesOversizedErrorBody(t *testing.T) {
	t.Parallel()
	initClient()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.CopyN(w, zeroReader{}, constant.MaxUpstreamErrorBodyBytes+1024)
	}))
	t.Cleanup(server.Close)

	proxy := transport.NewOpenAIProxy(inflight.NewTracker(), transport.NewEndpointGuard(nil))
	_, err := proxy.ForwardChatCompletion(context.Background(), vo.UpstreamEndpoint{
		Model:   "test-model",
		APIKey:  "test-key",
		BaseURL: server.URL,
	}, []byte(`{}`))
	if err == nil {
		t.Fatal("expected error for upstream 400")
	}
	var upErr *model.UpstreamError
	if !errors.As(err, &upErr) {
		t.Fatalf("expected UpstreamError, got %T: %v", err, err)
	}
	if int64(len(upErr.Body)) != constant.MaxUpstreamErrorBodyBytes {
		t.Fatalf("error body length = %d, want truncated to %d", len(upErr.Body), constant.MaxUpstreamErrorBodyBytes)
	}
}
