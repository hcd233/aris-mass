package prefill_spec

import (
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

// 命中时推理强度档位随规格一起透传
func TestPrefillSpecPassesReasoningEfforts(t *testing.T) {
	t.Parallel()
	want := []enum.ReasoningEffort{enum.ReasoningEffortNone, enum.ReasoningEffortLow, enum.ReasoningEffortXHigh}
	h := query.NewPrefillSpecHandler(&fakeSpecProvider{ok: true, spec: port.ModelSpec{ReasoningEfforts: want}})
	rsp, err := h.Handle(t.Context(), port.PrefillSpecQuery{UpstreamModel: "gpt-5.5"})
	if err != nil || !rsp.Found {
		t.Fatalf("found case: %+v err=%v", rsp, err)
	}
	if !slices.Equal(rsp.ReasoningEfforts, want) {
		t.Fatalf("reasoning efforts = %v, want %v", rsp.ReasoningEfforts, want)
	}
}
