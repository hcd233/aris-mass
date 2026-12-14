package middleware

import (
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/gofiber/fiber/v3"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/util"
)

// OAuthLoginStateCookieMiddleware 在登录发起响应前把生成的 state 写入浏览器绑定 Cookie（HttpOnly/SameSite=Lax）。
func OAuthLoginStateCookieMiddleware() func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		sink := &util.OAuthStateSink{}
		ctx = huma.WithValue(ctx, constant.CtxKeyOAuthStateSink, sink)
		next(ctx)
		state := sink.Get()
		if state == "" {
			return
		}
		fCtx := humafiber.Unwrap(ctx)
		fCtx.Cookie(&fiber.Cookie{
			Name:     constant.OAuthStateCookieName,
			Value:    state,
			Path:     constant.OAuthStateCookiePath,
			MaxAge:   int(constant.OAuthStateManagerTTL.Seconds()),
			HTTPOnly: true,
			Secure:   isSecureCookieRequest(fCtx),
			SameSite: fiber.CookieSameSiteLaxMode,
		})
	}
}

// OAuthCallbackStateCookieMiddleware 把回调请求携带的 state Cookie 注入上下文，并在响应后清除。
func OAuthCallbackStateCookieMiddleware() func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		fCtx := humafiber.Unwrap(ctx)
		cookieState := fCtx.Cookies(constant.OAuthStateCookieName)
		ctx = huma.WithValue(ctx, constant.CtxKeyOAuthStateCookie, cookieState)
		next(ctx)
		fCtx.Cookie(&fiber.Cookie{
			Name:     constant.OAuthStateCookieName,
			Value:    "",
			Path:     constant.OAuthStateCookiePath,
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
			HTTPOnly: true,
			Secure:   isSecureCookieRequest(fCtx),
			SameSite: fiber.CookieSameSiteLaxMode,
		})
	}
}

func isSecureCookieRequest(c fiber.Ctx) bool {
	if c.Protocol() == constant.HTTPSchemeHTTPS {
		return true
	}
	return strings.EqualFold(c.Get(constant.HTTPHeaderXForwardedProto), constant.HTTPSchemeHTTPS)
}
