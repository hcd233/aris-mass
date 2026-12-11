package constant

const (
	// ProxyErrorTemplate ProxyError 无 cause 时的错误消息模板
	ProxyErrorTemplate = "proxy error: status %d"
	// ProxyErrorWithCauseTemplate ProxyError 携带 cause 时的错误消息模板
	ProxyErrorWithCauseTemplate = "proxy error: status %d: %s"
	// UnknownProxyResultTypeTemplate adapter 收到未知 Result 类型时的错误消息模板
	UnknownProxyResultTypeTemplate = "unknown proxy result type %T"
	// AutoCacheControlMinPrefixChars 自动提示词缓存的最小前缀字符数（约 1000 tokens）：
	// 低于该阈值的请求不注入 cache_control，避免为一次性短请求支付缓存写入成本。
	AutoCacheControlMinPrefixChars = 4000
)
