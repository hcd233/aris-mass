// Package enum provides common enums for the application.
package enum

// ProviderType 上游 API 提供者类型（保留兼容性，新代码请使用 ProtocolType）
type ProviderType = string

const (

	// ProviderOpenAI OpenAI 兼容 API
	ProviderOpenAI ProviderType = "openai"

	// ProviderAnthropic Anthropic 兼容 API
	ProviderAnthropic ProviderType = "anthropic"
)

// ProtocolType 协议类型枚举
type ProtocolType = string

const (

	// ProtocolOpenAIChatCompletion OpenAI Chat Completions 协议
	ProtocolOpenAIChatCompletion ProtocolType = "openai-chat-completion"

	// ProtocolOpenAIResponse OpenAI Response API 协议
	ProtocolOpenAIResponse ProtocolType = "openai-response"

	// ProtocolAnthropicMessage Anthropic Messages 协议
	ProtocolAnthropicMessage ProtocolType = "anthropic-message"

	// ProtocolGoogleInteraction Google 原生 Interactions API。
	ProtocolGoogleInteraction ProtocolType = "google-interaction"

	// ProtocolOpenAIDecision OpenAI Decision API 协议
	ProtocolOpenAIDecision ProtocolType = "openai-decision"
)
