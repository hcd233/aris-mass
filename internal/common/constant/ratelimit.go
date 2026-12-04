package constant

import "time"

const (
	PeriodCallProxyLLM = 1 * time.Minute
	LimitCallProxyLLM  = 100

	// LimitCallProxyLLMToken 刻意等效不限（1 亿 TPM 远超任何真实用量）：
	// TPM 上限在此层有意留空，兜底约束在用户配额（APIKeyQuota）与上游自身限流。
	// 这是配置决定而非笔误，勿随意调回小值（会误伤长上下文/批量场景）。
	PeriodCallProxyLLMToken = 1 * time.Minute
	LimitCallProxyLLMToken  = 100000000

	PeriodRefreshToken = 1 * time.Minute
	LimitRefreshToken  = 10

	// Web JWT 分区兜底限流：覆盖 session / audit / dataset / metrics 等原本没有组级限流的
	// 重量级只读接口（全文检索、大范围聚合、NDJSON 导出）。按用户计数，容量足以吸收
	// 仪表盘 5s 自动刷新（6 接口 ≈ 72/min）与会话详情首屏突发（metadata + 消息 + 工具 + 图片）。
	PeriodWebAccess = 1 * time.Minute
	LimitWebAccess  = 300

	RateLimitKeyByIP = "ip"

	PeriodGetShareMetadata = 1 * time.Minute
	LimitGetShareMetadata  = 60

	PeriodListShareMessages = 1 * time.Minute
	LimitListShareMessages  = 60

	PeriodListShareTools = 1 * time.Minute
	LimitListShareTools  = 60

	// 分享页图片按张请求，限流放宽到覆盖一屏多图会话的点击加载。
	PeriodGetShareImage = 1 * time.Minute
	LimitGetShareImage  = 120
)
