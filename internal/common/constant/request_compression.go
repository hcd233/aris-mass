package constant

// 上游请求体压缩策略常量：编码名、体积区间、收益阈值、并发上限与跳过原因。
// 默认关闭：只有精确命中 UPSTREAM_GZIP_REQUEST_URLS / UPSTREAM_ZSTD_REQUEST_URLS 的目标才参与压缩。
const (
	RequestCompressionEncodingGzip = "gzip"
	RequestCompressionEncodingZstd = "zstd"

	// RequestCompressionMinBodyBytes 参与压缩的最小 JSON 请求体（含）
	RequestCompressionMinBodyBytes = 16 << 10
	// RequestCompressionMaxBodyBytes 参与压缩的最大 JSON 请求体（含）
	RequestCompressionMaxBodyBytes = 8 << 20
	// RequestCompressionGainPercent 采用压缩的上限比例：压缩后必须 ≤ 原文的该百分比
	RequestCompressionGainPercent = 95
	// RequestCompressionMaxConcurrent 每进程并行编码任务上限，满载立即跳过
	RequestCompressionMaxConcurrent = 2

	RequestCompressionSkipNotConfigured    = "not_configured"
	RequestCompressionSkipNotReplayable    = "not_replayable_request"
	RequestCompressionSkipExistingEncoding = "existing_content_encoding"
	RequestCompressionSkipTooSmall         = "body_too_small"
	RequestCompressionSkipTooLarge         = "body_too_large"
	RequestCompressionSkipCanceled         = "canceled"
	RequestCompressionSkipSaturated        = "encoder_saturated"
	RequestCompressionSkipEncodeError      = "encode_error"
	RequestCompressionSkipInsufficientGain = "insufficient_gain"

	// RequestCompressionPercentBase 百分比换算基数
	RequestCompressionPercentBase = 100

	// 配置校验失败原因（错误文本只含序号与原因，不含配置值）
	RequestCompressionInvalidAbsoluteURL = "must be an absolute https url"
	RequestCompressionInvalidScheme      = "scheme must be https"
	RequestCompressionInvalidHost        = "host is required"
	RequestCompressionInvalidCredentials = "credentials are not allowed"
	RequestCompressionInvalidWildcard    = "wildcards are not allowed"
	RequestCompressionInvalidQuery       = "query strings are not allowed"
	RequestCompressionInvalidFragment    = "fragments are not allowed"
)
