package modelsdev

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/application/model/query"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCatalogDiff(t *testing.T) {
	t.Parallel()
	var pair struct {
		V1 sonic.NoCopyRawMessage `json:"v1"`
		V2 sonic.NoCopyRawMessage `json:"v2"`
	}
	if err := sonic.Unmarshal(fixture(t, "legacy_diff"), &pair); err != nil {
		t.Fatal(err)
	}
	rows, err := compareCatalogs(t.Context(), pair.V1, pair.V2)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"lost": "missing", "us.lost": "new", "moved": "provider", "rejected": "rejected",
		"noCostRejected": "rejected", "noCostPaid": "changed",
	}
	for _, row := range rows {
		if row.ID == "noCostRejected" && !slices.Contains(row.Details, "missing_price") {
			t.Errorf("missing rejection reason: %+v", row)
		}
		if row.ID == "noCostPaid" && !slices.Contains(row.Details, "price@0") {
			t.Errorf("missing zero-price baseline: %+v", row)
		}
		if want[row.ID] != row.Kind {
			t.Errorf("unexpected: %+v", row)
		}
		delete(want, row.ID)
	}
	if len(want) != 0 {
		t.Errorf("missing changes: %v", want)
	}
}

// 仅供离线回放；旧格式绝不进入线上代码。
type legacyPrice struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	Read   float64 `json:"cache_read"`
	Write  float64 `json:"cache_write"`
}
type oldModel struct {
	Limit struct {
		Context int64 `json:"context"`
		Output  int64 `json:"output"`
	} `json:"limit"`
	Modalities struct {
		Input []string `json:"input"`
	} `json:"modalities"`
	Reasoning []struct {
		Type   string   `json:"type"`
		Values []string `json:"values"`
	} `json:"reasoning_options"`
	// v1 将缺失的 cost 解为零值，仍会生成一条免费基础档。
	Cost struct {
		legacyPrice
		Tiers []struct {
			legacyPrice
			Tier struct {
				Type string `json:"type"`
				Size int64  `json:"size"`
			} `json:"tier"`
		} `json:"tiers"`
	} `json:"cost"`
}
type oldProvider struct {
	Models map[string]oldModel `json:"models"`
}
type catalogDelta struct {
	ID, Old, New, Kind string
	Details            []string
}

func specChanged(before oldModel, now port.ModelSpec) bool {
	if before.Limit.Context != now.ContextLength || before.Limit.Output != now.MaxOutputTokens {
		return true
	}
	for _, kind := range enum.InputModalities {
		if slices.Contains(before.Modalities.Input, kind) != slices.Contains(now.InputModalities, kind) {
			return true
		}
	}
	values := []string{}
	for _, o := range before.Reasoning {
		if o.Type == "effort" {
			values = append(values, o.Values...)
		}
	}
	for _, level := range enum.ReasoningEfforts {
		if slices.Contains(values, level) != slices.Contains(now.ReasoningEfforts, level) {
			return true
		}
	}
	return false
}

func priceChanges(old oldModel, now *port.PrefillSpecResult) []string {
	if now.PricingIssue != "" {
		return []string{string(now.PricingIssue)}
	}
	bands := map[int64]legacyPrice{0: old.Cost.legacyPrice}
	for _, t := range old.Cost.Tiers {
		if t.Tier.Type == "context" {
			bands[t.Tier.Size] = t.legacyPrice
		}
	}
	starts := slices.Sorted(maps.Keys(bands))
	changes := []string{}
	if len(starts) != len(now.Rules) {
		changes = append(changes, "band count")
	}
	for idx, r := range now.Rules {
		if idx < len(starts) {
			start := starts[idx]
			changes = append(changes, bandChanges(start, bands[start], r)...)
		}
		if r.CacheCreation1hPrice != 0 {
			changes = append(changes, fmt.Sprintf("1h=%g", r.CacheCreation1hPrice))
		}
		if r.CacheCreation30mPrice != nil {
			changes = append(changes, fmt.Sprintf("30m=%g", *r.CacheCreation30mPrice))
		}
		if r.CacheCreation12hPrice != nil {
			changes = append(changes, fmt.Sprintf("12h=%g", *r.CacheCreation12hPrice))
		}
	}
	return changes
}

func compareCatalogs(ctx context.Context, v1, v2 []byte) ([]catalogDelta, error) {
	var old map[string]oldProvider
	if err := sonic.Unmarshal(v1, &old); err != nil {
		return nil, err
	}
	var index map[string]struct {
		Models map[string]sonic.NoCopyRawMessage `json:"models"`
	}
	if err := sonic.Unmarshal(v2, &index); err != nil {
		return nil, err
	}
	cat, err := modelsdev.ParseCatalog(v2)
	if err != nil {
		return nil, err
	}
	keys := legacyKeys(old)
	for _, p := range index {
		for k := range p.Models {
			if _, ok := keys[k]; !ok {
				keys[k] = ""
			}
		}
	}
	rows := []catalogDelta{}
	h := query.NewPrefillSpecHandler(cat)

	for _, k := range slices.Sorted(maps.Keys(keys)) {
		spec, ok, err := cat.Describe(ctx, k)
		if err != nil {
			return nil, err
		}
		p := keys[k]
		d := catalogDelta{ID: k, Old: p, New: spec.SourceProvider}
		switch {
		case p == "":
			d.Kind = "new"
		case !ok:
			d.Kind = "missing"
		default:
			result, err := h.Handle(ctx, port.PrefillSpecQuery{UpstreamModel: k})
			if err != nil {
				return nil, err
			}
			before := old[p].Models[k]
			d.Details = priceChanges(before, result)
			if specChanged(before, spec) {
				d.Details = append(d.Details, "spec")
			}
			switch {
			case p != spec.SourceProvider:
				d.Kind = "provider"
			case result.PricingIssue != "":
				d.Kind = "rejected"
			case len(d.Details) > 0:
				d.Kind = "changed"
			default:
				continue
			}
		}
		rows = append(rows, d)
	}
	return rows, nil
}

func TestCatalogReplay(t *testing.T) {
	t.Parallel()
	a, b := os.Getenv("MODELSDEV_V1_FILE"), os.Getenv("MODELSDEV_V2_FILE")
	if a == "" || b == "" {
		t.Skip("requires both local catalog snapshots")
	}
	v1, err := readSnapshot(a)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := readSnapshot(b)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := compareCatalogs(t.Context(), v1, v2)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.Kind]++
		t.Logf("%q %s %q -> %q %v", r.ID, r.Kind, r.Old, r.New, r.Details)
	}
	t.Logf("v1 bytes=%d sha256=%x v2 bytes=%d sha256=%x delta=%v", len(v1), sha256.Sum256(v1), len(v2), sha256.Sum256(v2), counts)
}

func BenchmarkV2ColdCatalog(b *testing.B) {
	file := os.Getenv("MODELSDEV_V2_FILE")
	if file == "" {
		b.Skip("requires a local v2 snapshot")
	}
	doc, err := readSnapshot(file)
	if err != nil {
		b.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(doc) }))
	defer srv.Close()
	b.SetBytes(int64(len(doc)))
	for b.Loop() {
		c := modelsdev.NewClient(srv.Client(), nil)
		c.Source = srv.URL
		if _, ok, err := c.Describe(b.Context(), "gpt-6.3-astra"); err != nil || !ok {
			b.Fatalf("hit=%v err=%v", ok, err)
		}
	}
}

func legacyKeys(old map[string]oldProvider) map[string]string {
	keys := make(map[string]string)
	for _, p := range slices.Concat(constant.ModelsDevOfficialProviders, slices.Sorted(maps.Keys(old))) {
		for k := range old[p].Models {
			if keys[k] == "" {
				keys[k] = p
			}
		}
	}
	return keys
}

func bandChanges(start int64, before legacyPrice, r dto.PricingRuleDTO) []string {
	var changes []string
	switch r.ContextMin {
	case start:
	case start + 1:
		changes = append(changes, "gt+1")
	default:
		changes = append(changes, "boundary")
	}
	price := legacyPrice{Input: r.InputPrice, Output: r.OutputPrice, Read: r.CacheReadPrice, Write: r.CacheCreationPrice}
	if before != price {
		changes = append(changes, fmt.Sprintf("price@%d", start))
	}
	return changes
}

func readSnapshot(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(filepath.Base(path))
}
