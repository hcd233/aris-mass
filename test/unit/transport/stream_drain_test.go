package transport_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alitto/pond/v2"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/gofiber/fiber/v3"
	"github.com/hcd233/aris-mass/internal/api/response"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
	"github.com/hcd233/aris-mass/internal/middleware"
	"github.com/valyala/fasthttp"
)

// 只控制业务收尾时机；Fiber writer、上游 HTTP body、软取消及任务队列均为真实实现。
type cleanupStream struct {
	io.ReadCloser
	finish func()
}

func (s cleanupStream) Read(_ context.Context, sink port.EventSink) error {
	var first [1]byte
	if _, err := io.ReadFull(s.ReadCloser, first[:]); err != nil {
		return err
	}
	if err := sink.WriteEvent("", first[:]); err != nil {
		return err
	}
	_, err := io.Copy(io.Discard, s.ReadCloser)
	return err
}

func (s cleanupStream) Close() error {
	s.finish()
	return s.ReadCloser.Close()
}

func TestDrainWaitsForDetachedStreamCleanup(t *testing.T) {
	t.Parallel()
	tracker := inflight.NewTracker()
	upstream := hangingUpstream(t, "x")
	proxy := transport.NewOpenAIProxy(tracker, transport.NewEndpointGuard(nil))
	workers := pond.NewPool(1)
	defer workers.StopAndWait()
	cleanup := make(chan struct{})
	allowSubmit := make(chan struct{})
	submitted := make(chan error, 1)
	stored := make(chan struct{})
	parent, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	app := fiber.New()
	app.Use(middleware.InflightMiddleware(tracker))
	api := humafiber.New(app, huma.DefaultConfig("stream", "1"))
	huma.Get(api, "/stream", func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
		// 已过准入；关闭新请求不能挡住这个请求随后注册的 writer。
		tracker.BeginDrain()
		result := &port.StreamResult{Open: func() (port.Stream, error) {
			body, err := proxy.OpenChatCompletionStream(parent, vo.UpstreamEndpoint{BaseURL: upstream.URL}, []byte("{}"))
			if err != nil {
				return nil, err
			}
			return cleanupStream{ReadCloser: body, finish: func() {
				close(cleanup)
				select {
				case <-allowSubmit:
					submitted <- workers.Go(func() { close(stored) })
				case <-parent.Done():
				}
			}}, nil
		}}
		return response.AdaptProxyResult(ctx, result, nil, nil)
	})
	var req fasthttp.RequestCtx
	req.Request.SetRequestURI("/stream")
	app.Handler()(&req) // 同步 handler 和中间件均已返回，writer 仍在独立 goroutine 上运行。
	stream := req.Response.BodyStream()
	if stream == nil {
		t.Fatal("response did not register a stream")
	}
	var frame [9]byte
	if _, err := io.ReadFull(stream, frame[:]); err != nil || string(frame[:]) != "data: x\n\n" {
		t.Fatalf("first frame %q: %v", frame, err)
	}
	if err := req.Response.CloseBodyStream(); err != nil { // reader 提早关闭不等于 writer 收尾。
		t.Fatal(err)
	}
	drained := make(chan bool, 1)
	go func() { drained <- tracker.Drain(parent, 0, 3*time.Second) }()
	select {
	case <-cleanup:
	case <-drained:
		t.Fatal("Drain returned before soft cancellation and writer cleanup")
	case <-time.After(2 * time.Second):
		t.Fatal("soft cancellation did not interrupt upstream read")
	}
	select {
	case <-drained:
		t.Fatal("Drain returned before writer submitted cleanup")
	default:
	}
	close(allowSubmit)
	if ok := <-drained; !ok {
		t.Fatal("stream was not released after writer exit")
	}
	workers.StopAndWait()
	if err := <-submitted; err != nil {
		t.Fatal(err)
	}
	select {
	case <-stored:
	default:
		t.Fatal("cleanup task did not run")
	}
}

func TestAdmittedGoogleRequestMayOpenUpstreamDuringDrain(t *testing.T) {
	t.Parallel()
	tracker := inflight.NewTracker()
	proxy := transport.NewGoogleProxy(tracker, transport.NewEndpointGuard(nil))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	app := fiber.New()
	app.Use(middleware.InflightMiddleware(tracker))
	api := humafiber.New(app, huma.DefaultConfig("relay", "1"))
	huma.Get(api, "/relay", func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
		tracker.BeginDrain()
		r, err := proxy.ForwardInteraction(ctx, vo.UpstreamEndpoint{BaseURL: upstream.URL}, []byte("{}"))
		if err != nil {
			t.Error(err)
			return nil, err
		}
		return &huma.StreamResponse{Body: func(c huma.Context) {
			defer func() { _ = r.Body.Close() }()
			_, _ = io.Copy(c.BodyWriter(), r.Body)
		}}, nil
	})
	var req fasthttp.RequestCtx
	req.Request.SetRequestURI("/relay")
	app.Handler()(&req)
	if got := string(req.Response.Body()); got != "ok" {
		t.Fatalf("admitted Google relay = %q", got)
	}
}
