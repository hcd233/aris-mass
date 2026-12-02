package constant

import "time"

// 订阅账号调度二期（会话识别、缓存感知亲和、被动额度、按额度调度）常量。
// 设计见 docs/superpowers/specs/2026-12-01-subscription-scheduling-design.md。
const (
	// ── 客户端原生会话头（大小写不敏感匹配；读取优先级见 SessionHeaderNames）──

	HTTPHeaderSessionAffinity          = "X-Session-Affinity"
	HTTPHeaderCodexSessionID           = "Session_id"
	HTTPHeaderSessionIDDash            = "Session-Id"
	HTTPHeaderClaudeCodeSessionID      = "X-Claude-Code-Session-Id"
	HTTPHeaderConversationID           = "X-Conversation-Id"
	HTTPHeaderDeepSeekHarnessSessionID = "X-Deepseek-Harness-Session-Id"
	HTTPHeaderGrokSessionID            = "X-Grok-Session-Id"
	HTTPHeaderGrokConvID               = "X-Grok-Conv-Id"
	HTTPHeaderClaudeCodeAgentID        = "X-Claude-Code-Agent-Id"
	HTTPHeaderClaudeCodeParentAgentID  = "X-Claude-Code-Parent-Agent-Id"
	SessionHeaderValueMaxLen           = 128
	SessionMetadataClientSessionID     = "aris_client_session_id"
	SessionMetadataAgentID             = "aris_agent_id"
	SessionMetadataParentAgentID       = "aris_parent_agent_id"
	AffinityKeySeparator               = "\x00"

	// ── 缓存感知亲和 ──

	// AffinityKeyV2Template 亲和映射 Redis key（userID, alias, 亲和键）；值为 AffinityValueTemplate
	AffinityKeyV2Template = "affinity:v2:%d:%s:%s"
	// AffinityValueTemplate 亲和映射值：端点 ID | 缓存价值（token）
	AffinityValueTemplate = "%d|%d"
	// AffinityValueSeparator 亲和映射值的分隔符
	AffinityValueSeparator = "|"
	// AffinityWorthMinTokens 跨轮粘住所需的最小缓存价值（上次调用的缓存读写 token）
	AffinityWorthMinTokens = 1024
	// AffinityHourTTL 写过 1h 缓存、ChatGPT 订阅或 DeepSeek 官方 API 的缓存变冷时间
	AffinityHourTTL = 60 * time.Minute
	// AffinityDeepSeekHost DeepSeek 官方 API 主机（前缀缓存约 1h）
	AffinityDeepSeekHost = "api.deepseek.com"

	// ── 订阅额度阈值与沉底 ──

	// SubscriptionQuotaLowPercent 订阅额度「偏低」阈值（用量百分比，含）
	SubscriptionQuotaLowPercent = 90
	// SubscriptionQuotaSpentPercent 订阅额度「用尽」阈值（用量百分比，含）
	SubscriptionQuotaSpentPercent = 98
	// EndpointSinkKeyTemplate 订阅端点被上游 429 后的沉底标记（值为 Unix 毫秒）
	EndpointSinkKeyTemplate = "upstream:sunk:%d"
	// EndpointSinkTTL 沉底标记存活时间
	EndpointSinkTTL = 30 * time.Minute

	// ── 响应头被动额度 ──

	// QuotaObserveInterval 同一订阅账号在单个 Pod 上的额度写库最小间隔（分级变化时不受限）
	QuotaObserveInterval = 30 * time.Second
	// QuotaObserveWriteTimeout 被动额度异步写库超时
	QuotaObserveWriteTimeout = 5 * time.Second
	// QuotaPercentScale Anthropic 利用率（0~1）到百分比（0~100）的换算系数
	QuotaPercentScale = 100
	// QuotaRejectedPercent 窗口状态为 rejected 时记入的用量
	QuotaRejectedPercent = 100

	AnthropicRateLimit5hUtilization  = "Anthropic-Ratelimit-Unified-5h-Utilization"
	AnthropicRateLimit5hReset        = "Anthropic-Ratelimit-Unified-5h-Reset"
	AnthropicRateLimit5hStatus       = "Anthropic-Ratelimit-Unified-5h-Status"
	AnthropicRateLimit7dUtilization  = "Anthropic-Ratelimit-Unified-7d-Utilization"
	AnthropicRateLimit7dReset        = "Anthropic-Ratelimit-Unified-7d-Reset"
	AnthropicRateLimit7dStatus       = "Anthropic-Ratelimit-Unified-7d-Status"
	AnthropicRateLimitStatusRejected = "rejected"

	CodexPrimaryUsedPercent         = "X-Codex-Primary-Used-Percent"
	CodexPrimaryWindowMinutes       = "X-Codex-Primary-Window-Minutes"
	CodexPrimaryResetAt             = "X-Codex-Primary-Reset-At"
	CodexPrimaryResetAfterSeconds   = "X-Codex-Primary-Reset-After-Seconds"
	CodexSecondaryUsedPercent       = "X-Codex-Secondary-Used-Percent"
	CodexSecondaryWindowMinutes     = "X-Codex-Secondary-Window-Minutes"
	CodexSecondaryResetAt           = "X-Codex-Secondary-Reset-At"
	CodexSecondaryResetAfterSeconds = "X-Codex-Secondary-Reset-After-Seconds"
	CodexActiveLimit                = "X-Codex-Active-Limit"
	CodexActiveLimitImageMarker     = "image"

	// QuotaScopedWindowPrefixSevenDay 带模型后缀的窗口前缀（如 seven_day_sonnet 只对 sonnet 计入）
	QuotaScopedWindowPrefixSevenDay = "seven_day_"
)

// SessionHeaderNames 客户端原生会话头的读取优先级（第一个非空值生效）。
// 前两项是一期已识别的会话头，保持最前以免存量客户端的亲和键变化。
var SessionHeaderNames = [...]string{
	HTTPHeaderOpencodeSession,
	HTTPHeaderSessionID,
	HTTPHeaderSessionAffinity,
	HTTPHeaderCodexSessionID,
	HTTPHeaderSessionIDDash,
	HTTPHeaderClaudeCodeSessionID,
	HTTPHeaderConversationID,
	HTTPHeaderDeepSeekHarnessSessionID,
	HTTPHeaderGrokSessionID,
}
