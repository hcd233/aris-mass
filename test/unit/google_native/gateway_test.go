package google_native_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	"github.com/bytedance/sonic"
	"github.com/gofiber/fiber/v3"
	"github.com/hcd233/aris-mass/internal/api"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/router"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type aliases struct {
	llmproxy.EndpointReadRepository
}

func (aliases) ListAliases(context.Context, uint) ([]*llmproxy.ModelAliasProjection, error) {
	return []*llmproxy.ModelAliasProjection{{Alias: "my-gemini"}, {Alias: "not-google"}}, nil
}
func TestGoogleGatewayNativeRoundTrip(t *testing.T) {
	t.Parallel()
	beforeHeaders := make(chan struct{})
	preCancelled := make(chan struct{})
	quietDone := make(chan struct{})
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get(constant.HTTPHeaderGoogleAPIKey) != "fixture-upstream" || r.Header.Get("Authorization") != "" {
			t.Error("wrong upstream credentials")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1beta/interactions":
			if strings.Contains(string(b), "wait-headers") {
				close(beforeHeaders)
				select {
				case <-r.Context().Done():
					close(preCancelled)
				case <-release:
				}
				return
			}
			if strings.Contains(string(b), "quiet") {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, ": hello\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					close(quietDone)
				case <-release:
				}
				return
			}
			if !strings.Contains(string(b), "real-model") {
				t.Error("upstream alias not rewritten")
			}
			if strings.Contains(string(b), "truncate") {
				w.Header().Set("Content-Length", "128")
				_, _ = io.WriteString(w, "{")
				return
			}
			if strings.Contains(string(b), "stream") {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"event_type\":\"interaction.completed\",\"interaction\":{\"status\":\"completed\"}}\n\n")
			} else {
				_, _ = io.WriteString(w, `{"status":"completed","id":"native-id"}`)
			}
		case "/v1beta/models/real-model:countTokens":
			if !strings.Contains(string(b), "models/real-model") {
				t.Error("nested model not rewritten")
			}
			_, _ = io.WriteString(w, `{"totalTokens":17}`)
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
		}
	}))
	defer up.Close()
	defer close(release)
	ep, err := aggregate.CreateEndpoint(1, "g", "", "", "fixture-upstream", false, false, false, false, enum.EndpointAuthAPIKey, aggregate.GoogleConfig{BaseURL: up.URL + "/v1beta", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := aggregate.CreateModel(2, "my-gemini", "real-model", 1, true, 0, 0, []enum.InputModality{"text"})
	if err != nil {
		t.Fatal(err)
	}
	u := usecase.NewGoogleNative(resolver{c: service.Candidate{Endpoint: ep, Model: m}}, newProxy(), aliases{}, new(recorder))
	mr := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer cache.Close()
	if err := mr.Set(fmt.Sprintf(constant.APIKeyAuthKeyTemplate, fmt.Sprintf("%x", sha256.Sum256([]byte("gateway-test")))), `{"apiKeyId":3,"apiKeyName":"g","userId":7}`); err != nil {
		t.Fatal(err)
	}
	if err := mr.Set(fmt.Sprintf(constant.JWTUserCacheKeyTemplate, 7), `{"name":"test","permission":"user"}`); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	router.RegisterGoogleRoutes(api.NewHumaAPI(app), u, &gorm.DB{}, cache)
	for _, tc := range []struct {
		method, path, body, key string
		status                  int
		want                    string
	}{{"GET", "/models", "", "", 401, "UNAUTHENTICATED"}, {"GET", "/models", "", "gateway-test", 200, "models/my-gemini"}, {"GET", "/models?pageSize=1001", "", "gateway-test", 200, "my-gemini"}, {"GET", "/models?pageToken=!!", "", "gateway-test", 400, "INVALID_ARGUMENT"}, {"POST", "/models/my-gemini:countTokens", `{"generateContentRequest":{"model":"models/my-gemini"}}`, "gateway-test", 200, "17"}, {"POST", "/interactions", `{"model":"my-gemini","input":"hi"}`, "gateway-test", 200, "native-id"}, {"POST", "/interactions", `{"model":"my-gemini","input":"hi","stream":true}`, "gateway-test", 200, "interaction.completed"}, {"POST", "/interactions", `{"model":"my-gemini","input":"truncate"}`, "gateway-test", 502, "UNAVAILABLE"}, {"POST", "/interactions", `{"model":"not-google"}`, "gateway-test", 404, "NOT_FOUND"}, {"POST", "/models/my-gemini:generateContent", "{}", "gateway-test", 404, "NOT_FOUND"}} {
		req := httptest.NewRequestWithContext(t.Context(), tc.method, "http://localhost/api/google/v1beta"+tc.path, strings.NewReader(tc.body))
		req.Header.Set(constant.HTTPHeaderGoogleAPIKey, tc.key)
		req.Header.Set("Content-Type", "application/json")
		rsp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rsp.Body)
		_ = rsp.Body.Close()
		if err != nil || rsp.StatusCode != tc.status || !strings.Contains(string(b), tc.want) || strings.Contains(string(b), "not-google") || strings.Contains(string(b), "fixture-upstream") {
			t.Errorf("%s: status=%d body=%s err=%v", tc.path, rsp.StatusCode, b, err)
		}
		if tc.status >= 400 && !sonic.Valid(b) {
			t.Error("invalid error JSON")
		}
	}
	// Exercise a real socket: app.Test buffers its result and cannot simulate disconnect.
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln, fiber.ListenConfig{DisableStartupMessage: true}) }()
	defer ln.Close()
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), "POST", "http://"+ln.Addr().String()+"/api/google/v1beta/interactions", strings.NewReader(`{"model":"my-gemini","input":"quiet","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(constant.HTTPHeaderGoogleAPIKey, "gateway-test")
	rsp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var first [1]byte
	if _, err := io.ReadFull(rsp.Body, first[:]); err != nil {
		t.Fatal(err)
	}
	_ = rsp.Body.Close()
	select {
	case <-quietDone:
	case <-time.After(8 * time.Second):
		t.Fatal("quiet upstream not canceled after downstream disconnected")
	}
	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"model":"my-gemini","input":"wait-headers","stream":true}`
	_, err = fmt.Fprintf(conn, "POST /api/google/v1beta/interactions HTTP/1.1\r\nHost: localhost\r\nx-goog-api-key: gateway-test\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(payload), payload)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-beforeHeaders:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream not reached")
	}
	_ = conn.Close()
	select {
	case <-preCancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream waiting for headers not canceled")
	}
}
