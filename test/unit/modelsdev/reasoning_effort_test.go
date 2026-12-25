package modelsdev

import (
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

func TestDescribeReasoningEfforts(t *testing.T) {
	t.Parallel()
	c := newTestClient(t, string(fixture(t, "client_v2")))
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
