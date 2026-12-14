package oauth2_cookie

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/gofiber/fiber/v3"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/middleware"
	"github.com/hcd233/aris-mass/internal/util"
)

func TestOAuthLoginStateCookieMiddleware_SetsHttpOnlyCookie(t *testing.T) {
	t.Parallel()
	app := fiber.New()
	api := humafiber.New(app, huma.DefaultConfig("OAuth Cookie Test", "1.0"))
	huma.Register(api, huma.Operation{
		OperationID: "oauthLoginCookie",
		Method:      http.MethodGet,
		Path:        "/login",
		Middlewares: huma.Middlewares{middleware.OAuthLoginStateCookieMiddleware()},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			OK bool `json:"ok"`
		}
	}, error) {
		if sink := util.OAuthStateSinkFromCtx(ctx); sink != nil {
			sink.Set("provider:github:test-state")
		}
		return &struct {
			Body struct {
				OK bool `json:"ok"`
			}
		}{Body: struct {
			OK bool `json:"ok"`
		}{OK: true}}, nil
	})

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/login", http.NoBody)
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 0})
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	cookie := findCookie(resp, constant.OAuthStateCookieName)
	if cookie == nil {
		t.Fatal("login response must set OAuth state binding cookie")
	}
	if cookie.Value != "provider:github:test-state" {
		t.Errorf("cookie value = %q, want generated state", cookie.Value)
	}
	if !cookie.HttpOnly {
		t.Error("state cookie must be HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("state cookie SameSite = %v, want Lax", cookie.SameSite)
	}
	if !strings.HasPrefix(cookie.Path, "/") {
		t.Errorf("state cookie path = %q, want absolute path", cookie.Path)
	}
}

func TestOAuthCallbackStateCookieMiddleware_ReadsAndClearsCookie(t *testing.T) {
	t.Parallel()
	app := fiber.New()
	api := humafiber.New(app, huma.DefaultConfig("OAuth Cookie Test", "1.0"))
	var gotCookie string
	huma.Register(api, huma.Operation{
		OperationID: "oauthCallbackCookie",
		Method:      http.MethodPost,
		Path:        "/callback",
		Middlewares: huma.Middlewares{middleware.OAuthCallbackStateCookieMiddleware()},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			OK bool `json:"ok"`
		}
	}, error) {
		gotCookie = util.CtxValueString(ctx, constant.CtxKeyOAuthStateCookie)
		return &struct {
			Body struct {
				OK bool `json:"ok"`
			}
		}{Body: struct {
			OK bool `json:"ok"`
		}{OK: true}}, nil
	})

	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/callback", http.NoBody)
	req.AddCookie(&http.Cookie{
		Name:     constant.OAuthStateCookieName,
		Value:    "provider:github:cookie-state",
		Path:     constant.OAuthStateCookiePath,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 0})
	if err != nil {
		t.Fatalf("callback request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if gotCookie != "provider:github:cookie-state" {
		t.Fatalf("handler saw state cookie %q, want provider:github:cookie-state", gotCookie)
	}
	cookie := findCookie(resp, constant.OAuthStateCookieName)
	if cookie == nil {
		t.Fatal("callback response must clear OAuth state cookie")
	}
	if cookie.MaxAge >= 0 && !cookie.Expires.Before(time.Now()) {
		t.Fatalf("callback response must expire state cookie, got MaxAge=%d Expires=%v", cookie.MaxAge, cookie.Expires)
	}
}

func findCookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}
