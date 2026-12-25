package model_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/model"
)

func miniMaxCodeTarget(t *testing.T) model.Target {
	t.Helper()
	for _, target := range model.Targets() {
		if target.Key() == "minimax-code" {
			return target
		}
	}
	t.Fatal("MiniMax Code is missing from aris model export")
	return nil
}

func TestMiniMaxCodeTarget_ConfigPaths(t *testing.T) {
	target := miniMaxCodeTarget(t)
	home := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", "")
	t.Setenv("MAVIS_DATA_DIR", "")
	if got := target.ConfigPaths(home); !slices.Equal(got, []string{filepath.Join(home, ".minimax", "config.yaml")}) {
		t.Fatalf("wrong default path: %v", got)
	}
	legacy := t.TempDir()
	t.Setenv("MAVIS_DATA_DIR", legacy)
	if got := target.ConfigPaths(home); !slices.Equal(got, []string{filepath.Join(legacy, "config.yaml")}) {
		t.Fatalf("wrong legacy path: %v", got)
	}
}

func TestMiniMaxCodeTarget_CreatesBYOKModels(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".minimax", "config.yaml")
	models := []api.ClientModel{
		{
			Alias: "team/vision", UpstreamModel: "private-upstream",
			ContextLength: 200000, MaxOutputTokens: 8192,
			Capabilities:     []string{"text", "image", "pdf", "video", "audio"},
			ReasoningEfforts: []string{"none", "low", "high"},
		},
		{Alias: "plain"},
	}
	if err := miniMaxCodeTarget(t).Write(
		path,
		"https://aris.example/",
		"test: key # sample",
		models,
	); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(readFileString(t, path)), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg) != 1 || cfg["custom_provider"] == nil {
		t.Fatal("export should only create custom_provider, not set a default")
	}
	provider := cfg["custom_provider"].(map[string]any)["aris-mass"].(map[string]any)
	if provider["kind"] != "custom" || provider["api"] != "openai-completions" || provider["enabled"] != true {
		t.Fatal("not an enabled OpenAI Completions provider")
	}
	opts := provider["options"].(map[string]any)
	if opts["baseURL"] != "https://aris.example/api/openai/v1" || opts["apiKey"] != "test: key # sample" {
		t.Fatal("incorrect endpoint or key")
	}
	entries := provider["models"].(map[string]any)
	vision := entries["team/vision"].(map[string]any)
	if len(entries) != 2 || vision["enabled"] != true || vision["attachment"] != true || vision["reasoning"] != true {
		t.Fatalf("missing multimodal model or capabilities: %v", entries)
	}
	want := map[string]any{
		"configuration_source": "manual",
		"limit":                map[string]any{"context": 200000, "output": 8192},
		"modalities": map[string]any{
			"input":  []any{"text", "image", "pdf", "video", "audio"},
			"output": []any{"text"},
		},
		"thinking": map[string]any{"effortOptions": []any{"none", "low", "high"}},
	}
	for key, expected := range want {
		if !reflect.DeepEqual(vision[key], expected) {
			t.Errorf("unexpected %s: %v", key, vision[key])
		}
	}
	plain := entries["plain"].(map[string]any)
	if plain["reasoning"] != nil || plain["thinking"] != nil || plain["attachment"] == true {
		t.Fatalf("invented model capabilities: %v", plain)
	}
	if !reflect.DeepEqual(plain["limit"], map[string]any{"context": 128000, "output": 64000}) ||
		!reflect.DeepEqual(plain["modalities"].(map[string]any)["input"], []any{"text"}) {
		t.Fatalf("missing text-only defaults: %v", plain)
	}
}

func TestMiniMaxCodeTarget_MergesExistingGateway(t *testing.T) {
	t.Parallel()
	const original = `# My profile
defaultModel: gateway/manual
provider: {minimax: {enabled: true}}
custom_provider:
  other: {api: openai-responses, options: {baseURL: https://aris.example/api/openai/v1}}
  gateway:
    name: My gateway
    kind: custom
    api: openai-completions
    options:
      baseURL: https://aris.example/api/openai/v1/
      apiKey: old-key
      headers: {X-Project: my-project}
    models:
      manual: {name: Keep}
      gpt-4o:
        name: My model # My custom label
        enabled: false
        limit: {context: 1, output: 1}
        tool_call: true
        thinking: {effortOptions: [high]}
`
	path := writeTempFile(
		t,
		t.TempDir(),
		"config.yaml",
		original,
	)
	// 已存在的只读备份也应被替换成权限为 0600 的新文件，而非沿用旧权限。
	if err := os.WriteFile(path+".bak", []byte("old backup"), 0o400); err != nil {
		t.Fatal(err)
	}
	target := miniMaxCodeTarget(t)
	write := func() {
		t.Helper()
		if err := target.Write(
			path,
			"https://aris.example",
			"new-key",
			fixtureModels,
		); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if readFileString(t, path+".bak") != original {
		t.Fatal("original profile was not backed up")
	}
	for _, file := range []string{path, path + ".bak"} {
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("expected private file %s: %v", file, err)
		}
	}
	updated := readFileString(t, path)
	write()
	if updated != readFileString(t, path) {
		t.Fatal("repeat export changed the profile")
	}
	if !strings.Contains(updated, "# My custom label") {
		t.Error("lost the model name comment")
	}
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(updated), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["defaultModel"] != "gateway/manual" || cfg["provider"] == nil || !strings.Contains(updated, "# My profile") {
		t.Fatal("changed default, managed provider or unrelated comment")
	}
	providers := cfg["custom_provider"].(map[string]any)
	if len(providers) != 2 || providers["other"].(map[string]any)["api"] != "openai-responses" {
		t.Fatal("added a duplicate provider or modified a different protocol")
	}
	gateway := providers["gateway"].(map[string]any)
	opts := gateway["options"].(map[string]any)
	if gateway["name"] != "My gateway" || opts["apiKey"] != "new-key" || opts["headers"] == nil {
		t.Fatal("failed to refresh credentials while preserving local options")
	}
	entries := gateway["models"].(map[string]any)
	if len(entries) != 3 || entries["manual"] == nil || entries["sonnet"] == nil {
		t.Fatal("model merge lost a manual or newly selected model")
	}
	gpt := entries["gpt-4o"].(map[string]any)
	if gpt["name"] != "My model" || gpt["tool_call"] != true || gpt["thinking"] == nil {
		t.Fatal("lost manually configured model settings")
	}
	if gpt["enabled"] != true || gpt["limit"].(map[string]any)["context"] != 128000 {
		t.Fatal("selected model was not refreshed")
	}
}

func TestMiniMaxCodeTarget_RefreshesResponsesCapabilities(t *testing.T) {
	t.Parallel()
	const original = `defaultModel: aris-mass/vision
custom_provider:
  aris-mass:
    api: openai-responses
    options: {baseURL: https://aris.example/api/openai/v1/}
    models:
      vision:
        name: My model
        configuration_source: auto
        modalities: {input: [text]}
        thinking: {effortOptions: [low]}
      untouched: {configuration_source: auto}
`
	path := writeTempFile(
		t,
		t.TempDir(),
		"config.yaml",
		original,
	)
	if err := miniMaxCodeTarget(t).Write(
		path,
		"https://aris.example",
		"test-key",
		[]api.ClientModel{{
			Alias:            "vision",
			Capabilities:     []string{"text", "image", "pdf"},
			ReasoningEfforts: []string{"low", "high", "xhigh"},
		}},
	); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(readFileString(t, path)), &cfg); err != nil {
		t.Fatal(err)
	}
	providers := cfg["custom_provider"].(map[string]any)
	gateway := providers["aris-mass"].(map[string]any)
	if len(providers) != 1 || gateway["api"] != "openai-responses" || cfg["defaultModel"] != "aris-mass/vision" {
		t.Fatal("changed the provider, protocol or default model")
	}
	models := gateway["models"].(map[string]any)
	if models["untouched"].(map[string]any)["configuration_source"] != "auto" {
		t.Fatal("changed an unselected model")
	}
	vision := models["vision"].(map[string]any)
	if vision["name"] != "My model" || vision["configuration_source"] != "manual" {
		t.Fatal("expected explicitly configured capabilities on the existing model")
	}
	input := vision["modalities"].(map[string]any)["input"]
	efforts := vision["thinking"].(map[string]any)["effortOptions"]
	if vision["attachment"] != true || !reflect.DeepEqual(input, []any{"text", "image", "pdf"}) {
		t.Errorf("unexpected modalities: %v", input)
	}
	if vision["reasoning"] != true || !reflect.DeepEqual(efforts, []any{"low", "high", "xhigh"}) {
		t.Errorf("unexpected efforts: %v", efforts)
	}
}

func TestMiniMaxCodeTarget_RefreshesChatWithOccupiedID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", home)
	target := miniMaxCodeTarget(t)
	path := target.ConfigPaths(home)[0]
	putConfig(t, path, `custom_provider:
  aris-mass: {api: openai-responses, options: {baseURL: https://other.example/api/openai/v1, apiKey: other}}
  local: {api: openai-completions, options: {baseURL: https://aris.example/api/openai/v1, apiKey: old}}`)
	choices, err := model.InspectTarget(target, home, gateway)
	if err != nil || len(choices) != 1 || choices[0].ID != "local" {
		t.Fatalf("expected only the local chat connection: %v", err)
	}
	for range 2 {
		if err := target.Write(path, gateway, "new", fixtureModels); err != nil {
			t.Fatal(err)
		}
	}
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(readFileString(t, path)), &cfg); err != nil {
		t.Fatal(err)
	}
	providers := cfg["custom_provider"].(map[string]any)
	foreign := providers["aris-mass"].(map[string]any)
	opts := foreign["options"].(map[string]any)
	if opts["apiKey"] != "other" || opts["baseURL"] != "https://other.example/api/openai/v1" || foreign["models"] != nil {
		t.Fatal("overwrote another gateway")
	}
	local := providers["local"].(map[string]any)
	if len(providers) != 2 || local["options"].(map[string]any)["apiKey"] != "new" || local["models"] == nil {
		t.Fatal("local provider was not refreshed in place")
	}
}

func TestMiniMaxCodeTarget_RejectsUnsafeProfile(t *testing.T) {
	t.Parallel()
	const gateway = "{api: openai-completions, options: {baseURL: https://aris.example/api/openai/v1}}"
	for name, content := range map[string]string{
		"inherited models": `defaultModel: gateway/manual
custom_provider:
  gateway:
    api: openai-completions
    options: {baseURL: https://aris.example/api/openai/v1}
    <<: {models: {manual: {name: Keep}}}`,
		"shared list element": `custom_provider:
  gateway:
    api: openai-completions
    options: {baseURL: https://aris.example/api/openai/v1}
    models:
      gpt-4o: {modalities: {input: [&t text]}}
      manual: {modalities: {input: [*t]}}`,
		"shared credentials": `custom_provider:
  gateway:
    api: openai-completions
    options: &shared {baseURL: https://aris.example/api/openai/v1, apiKey: old-key}
  other: {api: openai-responses, options: *shared}`,
		"alias as provider key": `custom_provider:
  aris-mass:
    name: &aris-mass other
    api: openai-responses
    options: {baseURL: https://aris.example/api/openai/v1}
  *aris-mass : {api: openai-responses, options: {baseURL: https://other.example/api/openai/v1}}`,
		"empty provider id": "custom_provider: {\"\": " + gateway + "}",
		"responses on another gateway": `custom_provider:
  aris-mass: {api: openai-responses, options: {baseURL: https://other.example/api/openai/v1}}`,
		"ambiguous aris protocols": `custom_provider:
  aris-mass: {api: openai-responses, options: {baseURL: https://aris.example/api/openai/v1}}
  chat: ` + gateway,
		"unrelated provider id": "custom_provider: {aris-mass: {api: openai-responses}}",
		"invalid yaml":          "custom_provider: [",
		"wrong shape":           "custom_provider: []",
		"wrong model list":      "custom_provider: {aris-mass: {models: []}}",
		"multiple documents":    "defaultModel: first\n---\ndefaultModel: second",
		"ambiguous providers":   "custom_provider:\n  one: " + gateway + "\n  two: " + gateway,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := writeTempFile(
				t,
				t.TempDir(),
				"config.yaml",
				content,
			)
			err := miniMaxCodeTarget(t).Write(
				path,
				"https://aris.example",
				"test-key",
				fixtureModels,
			)
			if err == nil || readFileString(t, path) != content {
				t.Fatal("expected error without writing the profile")
			}
		})
	}
}
