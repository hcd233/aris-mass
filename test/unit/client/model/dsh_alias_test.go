package model_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/model"
)

func TestDSHWrite_PreservesAliasedEfforts(t *testing.T) {
	t.Parallel()
	const patch = `- id: llm-pi-ai
  config:
    providers:
      aris:
        models:
          - id: template
            manualLevel: &manual custom
            levels: &levels {off: null, high: *manual, low: low}
          - id: retained
            reasoningEfforts: `
	for name, mapping := range map[string]string{
		"value alias":         "{off: null, high: *manual, low: low}",
		"whole mapping alias": "*levels",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), ".dsh", "profiles", "desktop")
			path := writeTempFile(t, dir, "cordis.patch.yml", patch+mapping+"\n")
			models := []api.ClientModel{{Alias: "retained"}}
			for range 2 {
				if err := (model.DSHTarget{}).Write(path, "https://aris.example.com", "sk-test", models); err != nil {
					t.Fatal(err)
				}
				content := readFileString(t, path)
				provider := dshProvider(t, dshEntries(t, content), "aris")
				got, _ := dshModelByID(t, provider, "retained")["reasoningEfforts"].(map[string]any)
				if len(got) != 3 || got["off"] != nil || got["high"] != "custom" || got["low"] != "low" {
					t.Fatalf("re-export lost effort values: %v", got)
				}
				off := strings.Index(content, "off:")
				high := strings.Index(content, "high:")
				low := strings.Index(content, "low:")
				if off < 0 || high <= off || low <= high {
					t.Fatalf("expected off, high, low in order:\n%s", content)
				}
			}
		})
	}
}
