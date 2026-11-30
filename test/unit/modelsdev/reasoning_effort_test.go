package modelsdev

import (
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

// reasoning_options 只消费 type=effort：未知值（default）丢弃，按枚举序输出；toggle/budget_tokens 忽略
func TestDescribeReasoningEfforts(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, `{"anthropic":{"models":{
		"claude-opus-4-7":{"reasoning_options":[{"type":"toggle"},{"type":"effort","values":["max","low","default","high"]},{"type":"budget_tokens","min":1024}]},
		"gemini-like":{"reasoning_options":[{"type":"budget_tokens","min":128}]},
		"plain":{}}}}`)
	spec, ok, err := c.Describe(t.Context(), "claude-opus-4-7")
	if err != nil || !ok {
		t.Fatalf("describe: ok=%v err=%v", ok, err)
	}
	want := []enum.ReasoningEffort{enum.ReasoningEffortLow, enum.ReasoningEffortHigh, enum.ReasoningEffortMax}
	if !slices.Equal(spec.ReasoningEfforts, want) {
		t.Fatalf("reasoning efforts = %v, want %v", spec.ReasoningEfforts, want)
	}
	for _, id := range []string{"gemini-like", "plain"} {
		spec, ok, err := c.Describe(t.Context(), id)
		if err != nil || !ok {
			t.Fatalf("describe %s: ok=%v err=%v", id, ok, err)
		}
		if len(spec.ReasoningEfforts) != 0 {
			t.Fatalf("%s must have no reasoning efforts, got %v", id, spec.ReasoningEfforts)
		}
	}
}
