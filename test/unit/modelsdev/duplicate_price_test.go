package modelsdev

import (
	"testing"

	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
)

func TestCatalogDuplicatePriceKeys(t *testing.T) {
	t.Parallel()
	c, err := modelsdev.ParseCatalog(fixture(t, "duplicate_prices_v2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cost", "text", "input", "price", "escaped", "cache", "unit", "threshold", "override", "reason", "multiplier"} {
		for _, suffix := range []string{"-a", "-b"} {
			id := key + suffix
			s, ok, err := c.Describe(t.Context(), id)
			if err != nil || !ok || s.PricingIssue == "" || len(s.Quote.Tiers) != 0 || s.ContextLength != 100 {
				t.Errorf("%s: %+v %v", id, s, err)
			}
		}
	}
	s, ok, err := c.Describe(t.Context(), "unit-override")
	if err != nil || !ok || s.PricingIssue != "unsupported_unit" || len(s.Quote.Tiers) != 0 || s.ContextLength != 100 {
		t.Errorf("unit override: %+v %v", s, err)
	}
	s, ok, err = c.Describe(t.Context(), "ok")
	if err != nil || !ok || s.PricingIssue != "" || len(s.Quote.Tiers) != 1 || s.Quote.Tiers[0].Input != 4 {
		t.Errorf("control: %+v %v", s, err)
	}
}
