package model_handler

import (
	"context"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/handler"
)

type prefillSource struct{ spec port.ModelSpec }

func (s prefillSource) Describe(_ context.Context, name string) (port.ModelSpec, bool, error) {
	if name == "error" {
		return port.ModelSpec{}, false, ierr.New(ierr.ErrInternal, "sensitive detail")
	}
	return s.spec, name == "hit", nil
}

func prefillWire(t *testing.T, name string, spec port.ModelSpec) map[string]sonic.NoCopyRawMessage {
	t.Helper()
	h := handler.NewModelHandler(handler.ModelDependencies{Prefill: query.NewPrefillSpecHandler(prefillSource{spec: spec})})
	rsp, err := h.HandlePrefillSpec(t.Context(), &dto.ModelSpecPrefillReq{UpstreamModel: name})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sonic.Marshal(rsp.Body)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]sonic.NoCopyRawMessage{}
	if err := sonic.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["data"] != nil {
		t.Fatal("unexpected data wrapper")
	}
	return fields
}

func TestHandlePrefillSpecFreePrice(t *testing.T) {
	t.Parallel()
	zero := 0.0
	spec := port.ModelSpec{SourceProvider: "openai", Quote: port.PricingQuote{Tiers: []port.PricingTier{{CacheCreation30m: &zero}}}}
	got := prefillWire(t, "hit", spec)
	var pricing dto.PricingDTO
	if err := sonic.Unmarshal(got["pricing"], &pricing); err != nil {
		t.Fatal(err)
	}
	if string(got["sourceProvider"]) != `"openai"` || pricing.Currency != "USD" || len(pricing.Rules) != 1 {
		t.Fatalf("result: %+v", pricing)
	}
	rule := pricing.Rules[0]
	if rule.CacheCreation30mPrice == nil || *rule.CacheCreation30mPrice != 0 || rule.CacheCreation12hPrice != nil {
		t.Fatalf("wrong TTLs %+v", rule)
	}
}

func TestHandlePrefillSpecWire(t *testing.T) {
	t.Parallel()
	for _, name := range []string{" ", "miss", "error", "hit"} {
		got := prefillWire(t, name, port.ModelSpec{ContextLength: 100})
		if got["pricing"] != nil {
			t.Errorf("%s: unexpected pricing %s", name, got["pricing"])
		}
		if (string(got["found"]) == "true") != (name == "hit") {
			t.Fatalf("%s found=%s", name, got["found"])
		}
		if (string(got["lookupIssue"]) == `"unavailable"`) != (name == "error") {
			t.Errorf("%s issue=%s", name, got["lookupIssue"])
		}
		if name == "hit" && (string(got["pricingIssue"]) != `"missing_price"` || string(got["contextLength"]) != "100") {
			t.Errorf("missing price lost: %s", got["pricingIssue"])
		}
	}
}
