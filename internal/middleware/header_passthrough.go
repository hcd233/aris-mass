package middleware

import (
	"github.com/danielgtaylor/huma/v2"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// passthroughExcludedHeaders 不透传到上游的请求头。
// Fiber 已标准化 header name，使用 HTTPHeader 常量直接匹配。
// 客户端鉴权头与 Cookie 一律不透传：上游鉴权由 transport 层独立设置，
// 透传会把代理自身 API Key / 会话 Cookie 泄露给第三方上游。
var passthroughExcludedHeaders = map[string]struct{}{
	constant.HTTPHeaderGoogleAPIKey:       {},
	constant.HTTPHeaderAuthorization:      {},
	constant.HTTPHeaderAPIKey:             {},
	constant.HTTPHeaderCookie:             {},
	constant.HTTPHeaderContentLength:      {},
	constant.HTTPHeaderAcceptEncoding:     {},
	constant.HTTPHeaderHost:               {},
	constant.HTTPHeaderConnection:         {},
	constant.HTTPHeaderTransferEncoding:   {},
	constant.HTTPHeaderUpgrade:            {},
	constant.HTTPHeaderProxyAuthorization: {},
	constant.HTTPHeaderProxyAuthenticate:  {},
	constant.HTTPHeaderTE:                 {},
	constant.HTTPHeaderTrailer:            {},
	constant.HTTPHeaderXForwardedFor:      {},
	constant.HTTPHeaderXForwardedProto:    {},
	constant.HTTPHeaderXForwardedPort:     {},
	constant.HTTPHeaderXRealIP:            {},
	constant.HTTPHeaderRemoteHost:         {},
}

// HeaderPassthroughMiddleware 透传请求头到上游的中间件
//
// 从客户端请求头中排除代理自身管理的头后，存入 context，
// 供传输层在构建上游请求时使用。
func HeaderPassthroughMiddleware() func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		passthroughHeaders := make(map[string]string, 8)
		ctx.EachHeader(func(name, value string) {
			if _, excluded := passthroughExcludedHeaders[name]; !excluded {
				passthroughHeaders[name] = value
			}
		})
		ctx = huma.WithValue(ctx, constant.CtxKeyPassthroughHeaders, passthroughHeaders)
		ctx = huma.WithValue(ctx, constant.CtxKeyPassthroughResponseHeaders, make(map[string]string, 4))
		next(ctx)
	}
}
