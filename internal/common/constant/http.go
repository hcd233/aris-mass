package constant

import "time"

const (
	HTTPMaxIdleConns          = 100
	HTTPMaxIdleConnsPerHost   = 20
	HTTPClientTimeout         = 5 * time.Minute
	HTTPDialTimeout           = 10 * time.Second
	HTTPKeepAlive             = 30 * time.Second
	HTTPTLSHandshakeTimeout   = 10 * time.Second
	HTTPResponseHeaderTimeout = 60 * time.Second
	HTTPIdleConnTimeout       = 90 * time.Second

	// BulkheadRetryAfterSeconds 信号量满载时建议客户端重试的秒数
	BulkheadRetryAfterSeconds = 5

	// HTTPHeader HTTP 头部常量（全部使用标准 Title-Case 格式）
	HTTPHeaderAccept              = "Accept"
	HTTPHeaderAcceptEncoding      = "Accept-Encoding"
	HTTPHeaderAcceptLanguage      = "Accept-Language"
	HTTPHeaderAuthorization       = "Authorization"
	HTTPHeaderAPIKey              = "X-Api-Key"
	HTTPHeaderAnthropicVersion    = "Anthropic-Version"
	HTTPHeaderAnthropicBeta       = "anthropic-beta"
	HTTPHeaderChatGPTAccountID    = "chatgpt-account-id"
	HTTPHeaderOriginator          = "Originator"
	HTTPHeaderXApp                = "x-app"
	HTTPHeaderCacheControl        = "Cache-Control"
	HTTPHeaderConnection          = "Connection"
	HTTPHeaderContentEncoding     = "Content-Encoding"
	HTTPHeaderContentLength       = "Content-Length"
	HTTPHeaderContentType         = "Content-Type"
	HTTPHeaderCookie              = "Cookie"
	HTTPHeaderETag                = "ETag"
	HTTPHeaderHost                = "Host"
	HTTPHeaderLastModified        = "Last-Modified"
	HTTPHeaderProxyAuthenticate   = "Proxy-Authenticate"
	HTTPHeaderProxyAuthorization  = "Proxy-Authorization"
	HTTPHeaderRemoteHost          = "Remote-Host"
	HTTPHeaderRetryAfter          = "Retry-After"
	HTTPHeaderSetCookie           = "Set-Cookie"
	HTTPHeaderTE                  = "TE"
	HTTPHeaderTraceID             = "X-Trace-Id"
	HTTPHeaderTrailer             = "Trailer"
	HTTPHeaderTransferEncoding    = "Transfer-Encoding"
	HTTPHeaderUpgrade             = "Upgrade"
	HTTPHeaderUserAgent           = "User-Agent"
	HTTPHeaderXAccelBuffering     = "X-Accel-Buffering"
	HTTPHeaderXTotalSessions      = "X-Total-Sessions"
	HTTPHeaderXForwardedFor       = "X-Forwarded-For"
	HTTPHeaderXForwardedPort      = "X-Forwarded-Port"
	HTTPHeaderXForwardedProto     = "X-Forwarded-Proto"
	HTTPHeaderOpencodeSession     = "X-Opencode-Session"
	HTTPHeaderSessionID           = "X-Session-Id"
	HTTPHeaderXRateLimitLimit     = "X-RateLimit-Limit"
	HTTPHeaderXRateLimitRemaining = "X-RateLimit-Remaining"
	HTTPHeaderXRealIP             = "X-Real-IP"

	HTTPAuthBearerPrefix           = "Bearer "
	HTTPContentTypeJSON            = "application/json"
	HTTPContentTypeProblemJSON     = "application/problem+json"
	HTTPContentTypeEventStream     = "text/event-stream"
	HTTPContentTypeNDJSON          = "application/x-ndjson"
	HTTPContentTypeTextPlain       = "text/plain; charset=utf-8"
	HTTPContentTypeFormURLEncoded  = "application/x-www-form-urlencoded"
	HTTPAcceptJSONAny              = "application/json, text/plain, */*"
	HTTPAttachmentFilenameTemplate = "attachment; filename=%q"
	HTTPCacheControlNoCache        = "no-cache"
	HTTPCacheControlNoStore        = "no-store"
	HTTPCacheControlImmutable      = "public, max-age=31536000, immutable"
	HTTPConnectionKeepAlive        = "keep-alive"
	HTTPTransferEncodingChunked    = "chunked"
	HTTPHeaderDisabled             = "no"

	HTTPSchemeHTTP  = "http"
	HTTPSchemeHTTPS = "https"

	// QueryParamAPIKeyID Playground 调用归属的 API Key ID（query 参数名）
	QueryParamAPIKeyID = "apiKeyID"

	// SSRF 防护主机名黑名单（urlguard.ValidateEndpointBaseURL）：localhost 与云元数据域名。
	HostnameLocalhost              = "localhost"
	HostnameLocalhostSuffix        = ".localhost"
	HostnameMetadataGoogleInternal = "metadata.google.internal"
	HostnameMetadataGoog           = "metadata.goog"
	// SSRF 防护网段黑名单：CGNAT 共享地址段（含阿里云元数据 100.100.100.200）。
	CGNATBlockedPrefix = "100.64.0.0/10"

	// MaxLLMProxyBodyBytes LLM 代理路由请求体大小上限（huma Operation.MaxBodyBytes）。
	// huma 语义：0 为默认 1MB，-1 为不限制。LLM 请求体可能包含长上下文、多模态
	// base64 内容（单图即可达数 MB），远超默认 1MB 限制，故代理路由显式放开 huma 层限制。
	// 注意：请求体仍受 fiber 层 MaxHTTPBodyBytes 兜底（见 api/fiber.go BodyLimit），
	// 防止无限 body + 全量内存缓冲导致的内存 DoS。
	MaxLLMProxyBodyBytes int64 = -1

	// MaxUpstreamResponseBytes 上游非流式响应体读取上限；超限按错误处理，防恶意 Endpoint 撑爆内存。
	MaxUpstreamResponseBytes int64 = 32 << 20
	// MaxUpstreamErrorBodyBytes 上游错误响应体保留上限；超出部分截断，避免大错误体占满内存或回传。
	MaxUpstreamErrorBodyBytes int64 = 1 << 20

	// MaxHTTPBodyBytes fiber 层全局请求体上限（BodyLimit）默认值，HTTP_BODY_LIMIT 环境变量可覆盖。
	// 超限 413 发生在 fasthttp 读请求阶段，不经过路由组中间件（应用日志不可见）；
	// 管理路由仍受 huma 默认 1MB 限制，此处仅兜底 LLM 代理路由放开后的大 body。
	// 生产覆盖为 48MB，需低于 openresty client_max_body_size（50m）。
	MaxHTTPBodyBytes int = 16 * 1024 * 1024
	// MinHTTPBodyBytes HTTP_BODY_LIMIT 下限：不低于 huma 管理路由默认 1MB，防误配导致管理接口全部 413。
	MinHTTPBodyBytes int = 1 * 1024 * 1024

	MIMETypeOctetStream = "application/octet-stream"
	// MIMETypeImagePrefix 图片 MIME 前缀
	MIMETypeImagePrefix = "image/"
	// MIMETypeImagePNG 等：消息图片存储版本允许的 MIME（按字节内容判定）
	MIMETypeImagePNG  = "image/png"
	MIMETypeImageJPEG = "image/jpeg"
	MIMETypeImageGIF  = "image/gif"
	MIMETypeImageWebP = "image/webp"
	// URLSchemeSeparator URL 协议分隔符
	URLSchemeSeparator = "://"
	// BytesPerKiB 1 KiB 字节数
	BytesPerKiB = 1024

	CORSAllowOrigins    = "http://localhost:3000"
	CORSPreflightMaxAge = 12 * time.Hour

	IdleTimeout = 2 * time.Minute
	// 阶段合计 435s，Fx 留 15s 给指标、触发器、日志和数据连接收尾。
	ShutdownTimeout          = 450 * time.Second
	CronStopTimeout          = 30 * time.Second
	PoolStopTimeout          = 45 * time.Second
	InflightDrainSoftTimeout = 5 * time.Minute
	InflightDrainHardTimeout = 30 * time.Second
	FiberShutdownTimeout     = 30 * time.Second
	ServerShuttingDownMsg    = "server is shutting down"
)

// HTTPHeaderGoogleAPIKey is never logged or forwarded from the incoming request.
const HTTPHeaderGoogleAPIKey = "X-Goog-Api-Key"
