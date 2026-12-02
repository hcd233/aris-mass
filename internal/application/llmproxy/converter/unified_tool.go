package converter

import (
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/dto"
)

// FromOpenAITool 从 OpenAI ChatCompletionTool 转换为 UnifiedTool
func FromOpenAITool(tool *dto.OpenAIChatCompletionTool) *vo.UnifiedTool {
	unified := &vo.UnifiedTool{}
	if tool.Function != nil {
		unified.Name = tool.Function.Name
		if tool.Function.Description != nil {
			unified.Description = *tool.Function.Description
		}
		if tool.Function.Parameters != nil {
			unified.Parameters = &tool.Function.Parameters.JSONSchemaProperty
		}
	}
	return unified
}

// FromAnthropicTool 从 Anthropic AnthropicTool 转换为 UnifiedTool
func FromAnthropicTool(tool *dto.AnthropicTool) *vo.UnifiedTool {
	unified := &vo.UnifiedTool{}
	if tool.Name != nil {
		unified.Name = *tool.Name
	}
	if tool.Description != nil {
		unified.Description = *tool.Description
	}
	if tool.InputSchema != nil {
		unified.Parameters = &tool.InputSchema.JSONSchemaProperty
	}
	return unified
}
