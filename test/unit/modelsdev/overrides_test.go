package modelsdev

import "testing"

func TestCatalogStandardScope(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"date", "hours", "holiday", "unknown", "complex", "reasoning", "gemini-4-argon"} {
		s := describe(t, "bands_v2", k)
		if s.PricingIssue != "unsupported_condition" || len(s.Quote.Tiers) != 0 || s.ContextLength != 1050000 {
			t.Errorf("%s: %+v", k, s)
		}
	}
	s := describe(t, "bands_v2", "skip")
	if len(s.Quote.Tiers) != 1 || s.Quote.Tiers[0].Input != 8 {
		t.Errorf("optional tiers altered standard: %+v", s)
	}
}

func TestCatalogMergeTiers(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"neg", "fraction", "overflow", "conflict"} {
		s := describe(t, "bands_v2", id)
		if s.PricingIssue != "invalid_tiers" || len(s.Quote.Tiers) != 0 {
			t.Errorf("%s: %+v", id, s)
		}
	}
	for _, id := range []string{"drop", "qwen-flash"} {
		s := describe(t, "bands_v2", id)
		if s.PricingIssue != "unsupported_cache" || len(s.Quote.Tiers) != 0 {
			t.Errorf("%s: %+v", id, s)
		}
	}
	if s := describe(t, "bands_v2", "dup"); len(s.Quote.Tiers) != 2 {
		t.Errorf("duplicate lower bound: %+v", s)
	}
	s := describe(t, "bands_v2", "split")
	v := s.Quote.Tiers
	if len(v) != 3 || v[1].ContextMin != 10 || v[1].Output != 40 || v[2].ContextMin != 20 || v[2].Output != 60 || v[2].CacheRead != .5 || v[2].CacheCreation1h != 2 {
		t.Fatalf("asymmetric: %+v", s)
	}
}

func TestCatalogAmbiguousPrice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		id, issue string
		count     int
	}{
		{"inherited", "unsupported_condition", 0}, {"overridden", "", 2}, {"duplicate", "unsupported_cache", 0}, {"explicit", "unsupported_cache", 0}, {"underflow", "invalid_price", 0}, {"zero", "", 1},
	} {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			s := describe(t, "ambiguous_prices", tc.id)
			if string(s.PricingIssue) != tc.issue || len(s.Quote.Tiers) != tc.count {
				t.Fatalf("got issue=%q count=%d; want %q/%d", s.PricingIssue, len(s.Quote.Tiers), tc.issue, tc.count)
			}
		})
	}
}
