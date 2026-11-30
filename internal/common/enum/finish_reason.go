// Package enum provides common enums for the application.
package enum

// FinishReason 完成原因
type FinishReason = string

const (

	// FinishReasonStop 自然停止点或提供的停止序列
	FinishReasonStop FinishReason = "stop"

	// FinishReasonLength 达到请求中指定的最大token数
	FinishReasonLength FinishReason = "length"

	// FinishReasonToolCalls 模型调用了工具
	FinishReasonToolCalls FinishReason = "tool_calls"

	// FinishReasonContentFilter 内容被内容过滤器标记
	FinishReasonContentFilter FinishReason = "content_filter"

	// FinishReasonFunctionCall 模型调用了函数（已废弃）
	FinishReasonFunctionCall FinishReason = "function_call"
)
