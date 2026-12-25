package modelsdev

import (
	"os"
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("fixtures/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func describe(t *testing.T, file, id string) port.ModelSpec {
	t.Helper()
	c, err := modelsdev.ParseCatalog(fixture(t, file))
	if err != nil {
		t.Fatal(err)
	}
	spec, ok, err := c.Describe(t.Context(), id)
	if err != nil || !ok {
		t.Fatalf("%s: hit=%v err=%v", id, ok, err)
	}
	return spec
}

func TestCatalogSelectsOneProvider(t *testing.T) {
	t.Parallel()
	s := describe(t, "catalog_v2", " m ")
	if s.SourceProvider != "openai" || s.ContextLength != 100 || s.MaxOutputTokens != 20 || len(s.Quote.Tiers) != 0 {
		t.Fatalf("mixed providers: %+v", s)
	}
	if !slices.Equal(s.InputModalities, []enum.InputModality{"text", "image", "pdf", "video", "audio"}) || !slices.Equal(s.ReasoningEfforts, []enum.ReasoningEffort{"low", "max"}) || len(s.SpecIssues) != 0 {
		t.Fatalf("normalization: %+v", s)
	}
	if got := describe(t, "catalog_v2", "third"); got.SourceProvider != "a" || got.ContextLength != 13 {
		t.Fatal(got)
	}
	c, err := modelsdev.ParseCatalog(fixture(t, "catalog_v2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"M", "only", ""} {
		if _, ok, err := c.Describe(t.Context(), k); ok || err != nil {
			t.Fatalf("unexpected match: %q", k)
		}
	}
}

func TestCatalogSpecIssues(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"bad", "missing", "wrong", "off", "budget"} {
		s := describe(t, "catalog_v2", id)
		want := id != "off" && id != "budget"
		if slices.Contains(s.SpecIssues, enum.PrefillReasoningEfforts) != want || len(s.ReasoningEfforts) != 0 {
			t.Fatalf("%s: %+v", id, s)
		}
		if id == "bad" && (s.ContextLength != 0 || len(s.SpecIssues) != 4) {
			t.Fatalf("invalid fields: %+v", s)
		}
	}
}

func TestCatalogRejectsWrongShape(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"<html>", "{}", `{"x":{"models":{}}}`, `{"x":{"models":{"m":{"cost":{"input":3}}}}}`} {
		if _, err := modelsdev.ParseCatalog([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
