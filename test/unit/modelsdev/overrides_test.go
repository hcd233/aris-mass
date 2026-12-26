package modelsdev

import (
	"reflect"
	"testing"

	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/application/model/port"
)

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

func TestCatalogOverridesInSourceOrder(t *testing.T) {
	t.Parallel()
	for id, want := range map[string][]port.PricingTier{
		"cross": {
			{Input: 8, Output: 40, CacheRead: 0.4, CacheCreation: 10,
				CacheCreation30m: lo.ToPtr(10.0), CacheCreation12h: lo.ToPtr(20.0)},
			{ContextMin: 100000, Input: 12, Output: 40, CacheRead: 0.4, CacheCreation: 10,
				CacheCreation30m: lo.ToPtr(10.0), CacheCreation12h: lo.ToPtr(20.0)},
			{ContextMin: 150000, Input: 12, Output: 60, CacheRead: 0.4, CacheCreation: 10,
				CacheCreation30m: lo.ToPtr(10.0), CacheCreation12h: lo.ToPtr(20.0)},
			{ContextMin: 200000, Input: 12, Output: 60, CacheRead: 0.8, CacheCreation: 10,
				CacheCreation30m: lo.ToPtr(10.0), CacheCreation12h: lo.ToPtr(20.0)},
			{ContextMin: 300000, Input: 12, Output: 60, CacheRead: 0.8,
				CacheCreation30m: lo.ToPtr(0.0), CacheCreation12h: lo.ToPtr(0.0)},
		},
		"reverse": {
			{Input: 8, Output: 40},
			{ContextMin: 100000, Input: 0, Output: 60},
			{ContextMin: 200000, Input: 0, Output: 60, CacheRead: 0.8},
		},
		"same-bound": {
			{Input: 8, Output: 40},
			{ContextMin: 100000, Input: 12, Output: 40},
			{ContextMin: 200000, Input: 12, Output: 40},
		},
		"equal": {
			{Input: 8, Output: 40, CacheRead: 0.4, CacheCreation: 5},
			{ContextMin: 100000, Input: 8, Output: 60, CacheCreation: 5},
			{ContextMin: 200000, Input: 8, Output: 60},
		},
	} {
		s := describe(t, "override_inheritance", id)
		if s.PricingIssue != "" || !reflect.DeepEqual(s.Quote.Tiers, want) {
			t.Errorf("%s: %+v", id, s)
		}
	}
}

func TestCatalogRejectsAmbiguousOverrides(t *testing.T) {
	t.Parallel()
	for issue, ids := range map[string][]string{
		"unsupported_cache": {
			"explicit-read", "ordinary-read", "explicit-write", "write-shape", "dup-cache", "dup-override-cache",
		},
		"unsupported_condition": {"reasoning", "dup-when", "dup-batch", "dup-region", "dup-multiplier"},
		"invalid_tiers":         {"dup-bound"},
		"invalid_price": {
			"dup-price", "dup-override-price", "dup-reasoning", "dup-override-reasoning",
			"dup-overrides", "dup-input", "dup-cost", "dup-unit",
		},
	} {
		for _, id := range ids {
			s := describe(t, "override_inheritance", id)
			if string(s.PricingIssue) != issue || len(s.Quote.Tiers) != 0 || s.ContextLength != 500000 {
				t.Errorf("%s: %+v", id, s)
			}
		}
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
