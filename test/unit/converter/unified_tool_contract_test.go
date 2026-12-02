package converter

import (
	"testing"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
)

func TestUnifiedToolPreservesOptionalParameters(t *testing.T) {
	t.Parallel()
	tool := &dto.OpenAIChatCompletionTool{
		Type:     enum.ToolTypeFunction,
		Function: &dto.OpenAIFunctionDefinition{Name: "list_colors"},
	}
	got := converter.FromOpenAITool(tool)
	if got.Name != tool.Function.Name || got.Parameters != nil {
		t.Fatalf("unexpected unified tool: %+v", got)
	}
}
