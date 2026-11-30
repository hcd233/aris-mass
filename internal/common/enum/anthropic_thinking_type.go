// Package enum provides common enums for the application.
package enum

// AnthropicThinkingType Anthropic thinking type values.
type AnthropicThinkingType = string

const (
	AnthropicThinkingTypeDisabled AnthropicThinkingType = "disabled"
	AnthropicThinkingTypeLow      AnthropicThinkingType = "low"
	AnthropicThinkingTypeMedium   AnthropicThinkingType = "medium"
	AnthropicThinkingTypeHigh     AnthropicThinkingType = "high"
	AnthropicThinkingTypeMinimal  AnthropicThinkingType = "minimal"
)

// ResponseReasoningEffort OpenAI Response API reasoning effort values.
type ResponseReasoningEffort = string

const (
	ResponseEffortLow     ResponseReasoningEffort = "low"
	ResponseEffortMedium  ResponseReasoningEffort = "medium"
	ResponseEffortHigh    ResponseReasoningEffort = "high"
	ResponseEffortXHigh   ResponseReasoningEffort = "xhigh"
	ResponseEffortNone    ResponseReasoningEffort = "none"
	ResponseEffortMinimal ResponseReasoningEffort = "minimal"
)
