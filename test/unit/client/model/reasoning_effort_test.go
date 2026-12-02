package model_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/client/api"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/model"
)

// reasoningModels 一个配了档位（含 none）、一个配了档位（不含 none）、一个未配置
var reasoningModels = []api.ClientModel{
	{Alias: "gpt-4o", Capabilities: []string{"text"}, ReasoningEfforts: []string{"none", "low", "medium", "high", "xhigh"}},
	{Alias: "ds", Capabilities: []string{"text"}, ReasoningEfforts: []string{"low", "high", "max"}},
	{Alias: "plain", Capabilities: []string{"text"}},
}

func readJSONMap(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := sonic.Unmarshal(data, &root); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	return root
}

// OpenCode：每档一个变体；内置 low/medium/high/max 中不支持的显式 disabled；未配置不写 reasoning/variants
func TestOpenCodeWrite_ReasoningVariants(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "opencode.json")
	if err := (model.OpenCodeTarget{}).Write(path, "https://aris.example.com", "sk-test", reasoningModels); err != nil {
		t.Fatal(err)
	}
	entries := readJSONMap(t, path)["provider"].(map[string]any)["aris-mass"].(map[string]any)["models"].(map[string]any)

	ds := entries["ds"].(map[string]any)
	if ds["reasoning"] != true {
		t.Fatalf("ds must enable reasoning: %v", ds)
	}
	variants := ds["variants"].(map[string]any)
	for _, e := range []string{"low", "high", "max"} {
		if got := variants[e].(map[string]any)["reasoningEffort"]; got != e {
			t.Fatalf("variant %s reasoningEffort = %v", e, got)
		}
	}
	if got := variants["medium"].(map[string]any)["disabled"]; got != true {
		t.Fatalf("unsupported builtin medium must be disabled, got %v", variants["medium"])
	}

	gpt := entries["gpt-4o"].(map[string]any)["variants"].(map[string]any)
	if got := gpt["none"].(map[string]any)["reasoningEffort"]; got != "none" {
		t.Fatalf("none variant = %v", gpt["none"])
	}
	if got := gpt["max"].(map[string]any)["disabled"]; got != true {
		t.Fatalf("unsupported max must be disabled, got %v", gpt["max"])
	}

	plain := entries["plain"].(map[string]any)
	if _, ok := plain["reasoning"]; ok {
		t.Fatalf("unconfigured model must not set reasoning: %v", plain)
	}
	if _, ok := plain["variants"]; ok {
		t.Fatalf("unconfigured model must not set variants: %v", plain)
	}
}

// Pi：支持档位同名透传、其余置 null；off 仅在支持 none 时映射 none；未配置省略 thinkingLevelMap
func TestPiWrite_ThinkingLevelMap(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "models.json")
	if err := (model.PiTarget{}).Write(path, "https://aris.example.com", "sk-test", reasoningModels); err != nil {
		t.Fatal(err)
	}
	entries := readJSONMap(t, path)["providers"].(map[string]any)["aris-mass"].(map[string]any)["models"].([]any)

	gpt := entries[0].(map[string]any)["thinkingLevelMap"].(map[string]any)
	if gpt["off"] != "none" || gpt["xhigh"] != "xhigh" || gpt["minimal"] != nil || gpt["max"] != nil {
		t.Fatalf("gpt thinkingLevelMap = %v", gpt)
	}
	if v, ok := gpt["max"]; !ok || v != nil {
		t.Fatalf("unsupported level must be explicit null, got %v (present=%v)", v, ok)
	}

	ds := entries[1].(map[string]any)["thinkingLevelMap"].(map[string]any)
	if _, ok := ds["off"]; ok {
		t.Fatalf("off must be omitted when none unsupported, got %v", ds)
	}
	if ds["max"] != "max" || ds["low"] != "low" || ds["medium"] != nil {
		t.Fatalf("ds thinkingLevelMap = %v", ds)
	}

	if _, ok := entries[2].(map[string]any)["thinkingLevelMap"]; ok {
		t.Fatalf("unconfigured model must omit thinkingLevelMap: %v", entries[2])
	}
}

// DSH：配置了档位则按由弱到强顺序覆盖 reasoningEfforts（off 恒在首位）；未配置保留手写值
func TestDSHWrite_ReasoningEfforts(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	patchPath := writeTempFile(t, filepath.Join(home, ".dsh", "profiles", "desktop"), "cordis.patch.yml", dshPatchFixture)
	writeTempFile(t, filepath.Join(home, ".dsh"), ".credentials.yaml", dshCredentialsFixture)

	models := []api.ClientModel{
		{Alias: "gpt-4o", Capabilities: []string{"text"}, ReasoningEfforts: []string{"none", "low", "high"}},
		{Alias: "ds", Capabilities: []string{"text"}, ReasoningEfforts: []string{"low", "high", "max"}},
	}
	if err := (model.DSHTarget{}).Write(patchPath, "https://aris.example.com", "sk-test", models); err != nil {
		t.Fatal(err)
	}
	content := readFileString(t, patchPath)
	dsOrder := "reasoningEfforts:\n              off: null\n              low: low\n              high: high\n              max: max\n"
	for _, want := range []string{
		"reasoningEfforts:\n              off: none\n              low: low\n              high: high\n",
		dsOrder,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("patch missing ordered efforts %q:\n%s", want, content)
		}
	}

	// 再导出一次未配置档位的同名模型：手写（上次写入）的 reasoningEfforts 原样保留
	if err := (model.DSHTarget{}).Write(patchPath, "https://aris.example.com", "sk-test", []api.ClientModel{{Alias: "ds", Capabilities: []string{"text"}}}); err != nil {
		t.Fatal(err)
	}
	reexport := readFileString(t, patchPath)
	if !strings.Contains(reexport, dsOrder) {
		t.Fatalf("unconfigured re-export reordered existing efforts:\n%s", reexport)
	}
	spec := dshModelByID(t, dshProvider(t, dshEntries(t, reexport), "aris"), "ds")
	efforts, ok := spec["reasoningEfforts"].(map[string]any)
	if !ok || len(efforts) != 4 || efforts["max"] != "max" {
		t.Fatalf("unconfigured re-export must keep existing reasoningEfforts, got %v", spec["reasoningEfforts"])
	}
}
