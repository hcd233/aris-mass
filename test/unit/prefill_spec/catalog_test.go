package prefill_spec

import (
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"os"
	"testing"
	"time"
)

func TestPrefillSpecV2Bands(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../modelsdev/fixtures/bands_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := modelsdev.ParseCatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := query.NewPrefillSpecHandler(c)
	for _, k := range []string{"larger", "excess"} {
		r, e := q.Handle(t.Context(), port.PrefillSpecQuery{UpstreamModel: k})
		if e != nil || len(r.Rules) != 0 || r.PricingIssue != "invalid_tiers" {
			t.Fatalf("%s: %+v %v", k, r, e)
		}
	}
	r, err := q.Handle(t.Context(), port.PrefillSpecQuery{UpstreamModel: "gpt-6.3-astra"})
	if err != nil || len(r.Rules) != 2 {
		t.Fatalf("bands: %+v err=%v", r, err)
	}
	if r.Rules[0].ContextMax != 272001 || r.Rules[1].ContextMax != 1050000 {
		t.Fatalf("bounds: %+v", r.Rules)
	}
	p, err := port.PricingFromDTO(&dto.PricingDTO{Currency: r.Currency, Rules: r.Rules})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ n, in, out, read, short, long int64 }{
		{271999, 8000000, 40000000, 400000, 10000000, 20000000}, {272000, 8000000, 40000000, 400000, 10000000, 20000000},
		{272001, 16000000, 60000000, 800000, 20000000, 40000000}, {1050000, 16000000, 60000000, 800000, 20000000, 40000000},
	} {
		rule := p.Match(time.Time{}, tc.n)
		if rule.InputMicro != tc.in || rule.OutputMicro != tc.out || rule.CacheReadMicro != tc.read || rule.CacheCreateMicro != tc.short || rule.CacheCreate30mMicro == nil || *rule.CacheCreate30mMicro != tc.short || rule.CacheCreate12hMicro == nil || *rule.CacheCreate12hMicro != tc.long {
			t.Errorf("at %d: %+v", tc.n, rule)
		}
	}
}
