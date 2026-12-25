package modelsdev

import (
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/samber/lo"
	"reflect"
	"testing"
)

func cachedSpec(t *testing.T, id string) port.ModelSpec {
	t.Helper()
	return describe(t, "cache_prices_v2", id)
}

func TestCatalogTextPrice(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]string{"missing": "missing_price", "noOutput": "missing_price", "unit": "unsupported_unit", "negative": "invalid_price", "small": "invalid_price", "big": "invalid_price", "invalid": "invalid_price"} {
		s := cachedSpec(t, id)
		if string(s.PricingIssue) != want || len(s.Quote.Tiers) != 0 || s.ContextLength != 100 {
			t.Errorf("%s: %+v", id, s)
		}
	}
	for id, want := range map[string]float64{"free": 0, "max": 1_000_000} {
		s := cachedSpec(t, id)
		if s.PricingIssue != "" || len(s.Quote.Tiers) != 1 || s.Quote.Tiers[0].Input != want {
			t.Errorf("%s: %+v", id, s)
		}
	}
}

func TestCatalogWriteTTL(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]port.PricingTier{
		"kimi-k3.2-flash":   {Input: 0.3, Output: 1.2, CacheRead: 0.006, CacheCreation: 0.3},
		"claude-sonnet-4-6": {Input: 3, Output: 15, CacheRead: 0.006, CacheCreation: 3.75, CacheCreation1h: 6},
		"kimi-k3.1-pro":     {CacheRead: 0.2, CacheCreation: 2, CacheCreation1h: 4},
		"short":             {Input: 3, Output: 15, CacheRead: 0.006, CacheCreation: 4},
		"responses":         {Input: 3, Output: 15, CacheRead: 0.006, CacheCreation: 10, CacheCreation30m: lo.ToPtr(10.0), CacheCreation12h: lo.ToPtr(20.0)},
		"freeTTL":           {Input: 3, Output: 15, CacheRead: 0.006, CacheCreation30m: lo.ToPtr(0.0), CacheCreation12h: lo.ToPtr(0.0)},
		"only30":            {Input: 3, Output: 15, CacheRead: 0.006, CacheCreation: 10, CacheCreation30m: lo.ToPtr(10.0)},
		"equal":             {CacheCreation: 10, CacheCreation30m: lo.ToPtr(10.0)},
	} {
		s := cachedSpec(t, id)
		if s.PricingIssue != "" || !reflect.DeepEqual(s.Quote.Tiers, []port.PricingTier{want}) {
			t.Errorf("%s: %+v", id, s)
		}
	}
}

func TestCatalogExplicitCacheConflict(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"conflict", "double", "freeLong", "badorder", "long", "mixed", "dup", "unknown", "array", "empty", "negativeTTL"} {
		s := cachedSpec(t, id)
		if s.PricingIssue != "unsupported_cache" || len(s.Quote.Tiers) != 0 {
			t.Errorf("%s: %+v", id, s)
		}
	}
}
