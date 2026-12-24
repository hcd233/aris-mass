// Package constant 常量
package constant

import "github.com/hcd233/aris-mass/internal/common/enum"

const (

	// CtxKeyInflightTracker 标记已由 HTTP 中间件准入的请求。
	CtxKeyInflightTracker enum.CtxKey = "inflightTracker"

	// CtxKeyJWTExpiresAt 是已验签的访问令牌截止时间。
	CtxKeyJWTExpiresAt enum.CtxKey = "jwtExpiresAt"

	// CtxKeyUserID undefined
	CtxKeyUserID enum.CtxKey = "userID"

	// CtxKeyUserName undefined
	CtxKeyUserName enum.CtxKey = "userName"

	// CtxKeyPermission undefined
	CtxKeyPermission enum.CtxKey = "permission"
	// CtxKeyTraceID undefined
	CtxKeyTraceID enum.CtxKey = "traceID"

	// CtxKeyLimiter undefined
	CtxKeyLimiter enum.CtxKey = "limiter"

	// CtxKeyTokenUsageReporter 注入 token 用量上报器
	CtxKeyTokenUsageReporter enum.CtxKey = "tokenUsageReporter"

	// CtxKeyClient 请求客户端User-Agent
	CtxKeyClient enum.CtxKey = "client"

	// CtxKeyAPIKeyID API Key ID（用于日志追踪）
	CtxKeyAPIKeyID enum.CtxKey = "apiKeyID"

	// CtxKeyAPIKeyName API Key 名称（用于 session 存储）
	CtxKeyAPIKeyName enum.CtxKey = "apiKeyName"

	// CtxKeyPassthroughHeaders 透传到上游的请求头
	CtxKeyPassthroughHeaders enum.CtxKey = "passthroughHeaders"

	// CtxKeyPassthroughResponseHeaders 从上游透传到客户端的响应头
	CtxKeyPassthroughResponseHeaders enum.CtxKey = "passthroughResponseHeaders"

	// CtxKeyLocale 请求语言环境
	CtxKeyLocale enum.CtxKey = "locale"

	// CtxKeySkipStore 命中 allow 型触发词，跳过 session/message/tool 存储
	CtxKeySkipStore enum.CtxKey = "skipStore"

	// CtxKeyFailureAuditDeferral 跨端点 fallback 期间暂存失败审计（仅终局失败提交）
	CtxKeyFailureAuditDeferral enum.CtxKey = "failureAuditDeferral"

	// CtxKeyEndpointAttempt 关联同一请求内依次尝试的候选端点。
	CtxKeyEndpointAttempt enum.CtxKey = "endpointAttempt"

	// CtxKeyUpstreamRetryObserver 记录该候选端点实际发生的同端点重试。
	CtxKeyUpstreamRetryObserver enum.CtxKey = "upstreamRetryObserver"

	// CtxKeyAttemptTicket 单次候选尝试的收尾票据（亲和提交、额度回写），由 runWithFallback 注入
	CtxKeyAttemptTicket enum.CtxKey = "attemptTicket"

	// CtxKeyClientIP 客户端 IP（由 InjectRequestMetaMiddleware 注入，用于 demo 访问审计）
	CtxKeyClientIP enum.CtxKey = "clientIP"

	// CtxKeyClientUA 客户端 User-Agent（由 InjectRequestMetaMiddleware 注入，用于 demo 访问审计）
	CtxKeyClientUA enum.CtxKey = "clientUA"

	// CtxKeyOAuthStateSink 登录发起 handler 回填生成的 state，供中间件写绑定 Cookie。
	CtxKeyOAuthStateSink enum.CtxKey = "oauthStateSink"

	// CtxKeyOAuthStateCookie 回调请求携带的浏览器绑定 Cookie 值。
	CtxKeyOAuthStateCookie enum.CtxKey = "oauthStateCookie"
)
