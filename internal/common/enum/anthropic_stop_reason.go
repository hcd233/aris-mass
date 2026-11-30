// Package enum provides common enums for the application.
package enum

// AnthropicStopReason Anthropic 消息停止原因
type AnthropicStopReason = string

const (
	// AnthropicStopReasonEndTurn 模型自然结束（end_turn）
	AnthropicStopReasonEndTurn AnthropicStopReason = "end_turn"

	// AnthropicStopReasonStop 触发停止序列（stop）
	AnthropicStopReasonStop AnthropicStopReason = "stop"

	// AnthropicStopReasonMaxTokens 达到最大 token 数（max_tokens）
	AnthropicStopReasonMaxTokens AnthropicStopReason = "max_tokens"

	// AnthropicStopReasonToolUse 模型调用工具（tool_use）
	AnthropicStopReasonToolUse AnthropicStopReason = "tool_use"

	// AnthropicStopReasonRefusal 流式分类器介入处理潜在策略违规（refusal）
	AnthropicStopReasonRefusal AnthropicStopReason = "refusal"
)
