package constant

import "time"

const (
	// ModelHealthKeyPrefix 模型不可用证据 key 的公共前缀
	ModelHealthKeyPrefix = "llm:model404:"
	// ModelHealthKeyTemplate 模型不可用证据的 Redis key 模板（%d = endpointID，%s = upstream model 摘要）
	ModelHealthKeyTemplate = ModelHealthKeyPrefix + "%d:%s"
	// ModelHealthScanMatch 扫描模型不可用证据的匹配模式
	ModelHealthScanMatch = ModelHealthKeyPrefix + "*"
	// ModelHealthKeyDigestLength 证据 key 中 upstream model 摘要长度（sha256 十六进制前 N 位）
	ModelHealthKeyDigestLength = 16
	// ModelHealthTTL 模型不可用证据的存活时间
	ModelHealthTTL = 30 * time.Minute
	// ModelHealthProbeMaxScan 单轮主动探测最多读取的证据条数
	ModelHealthProbeMaxScan = 100
	// ModelHealthProbeMaxRequests 单轮主动探测最多发起的请求数
	ModelHealthProbeMaxRequests = 10
	// ModelHealthProbeTimeout 单次主动探测的超时时间
	ModelHealthProbeTimeout = 10 * time.Second
	// ModelHealthProbePrompt 主动探测使用的最小用户消息
	ModelHealthProbePrompt = "ping"
	// ModelHealthProbeMaxTokens 主动探测的最大输出 token 数
	ModelHealthProbeMaxTokens = 1
	// ModelHealthProbeMaxBodyBytes 主动探测读取响应体的上限
	ModelHealthProbeMaxBodyBytes = 64 * 1024
	// ModelHealthHTTPStatusSuccessMin 成功状态码下界
	ModelHealthHTTPStatusSuccessMin = 200
	// ModelHealthHTTPStatusSuccessMax 成功状态码上界（不含）
	ModelHealthHTTPStatusSuccessMax = 300
	// ModelNotFoundCodeOpenAI OpenAI 渠道返回的模型不存在错误码
	ModelNotFoundCodeOpenAI = "model_not_found"
	// ModelNotFoundTypeAnthropic Anthropic 渠道返回的模型不存在错误类型
	ModelNotFoundTypeAnthropic = "not_found_error"
	// ModelErrorKeywordModel 错误消息中的模型关键词
	ModelErrorKeywordModel = "model"
	// ModelErrorKeywordNotFound 错误消息中的不存在短语
	ModelErrorKeywordNotFound = "not found"
	// ModelErrorKeywordDoesNotExist 错误消息中的不存在短语（变体）
	ModelErrorKeywordDoesNotExist = "does not exist"
	// ModelErrorKeywordUnsupported 错误消息中的不支持短语
	ModelErrorKeywordUnsupported = "unsupported"
)
