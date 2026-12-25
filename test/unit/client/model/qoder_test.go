package model_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/model"
)

var qoderFixtureModels = []api.ClientModel{
	{
		Alias:            "omni",
		ContextLength:    200000,
		MaxOutputTokens:  32000,
		Capabilities:     []string{"text", "image"},
		ReasoningEfforts: []string{"none", "minimal", "low", "high", "max"},
	},
	{
		Alias:        "plain",
		Capabilities: []string{"text"},
	},
}

// 国际版与国内版 settings 都存在时两个路径都返回（两个客户端都初始化过就都写）；
// 只存在一个时只返回该路径；都不存在时回落国内版路径，由 Write 提示先启动一次 Qoder。
func TestQoderTarget_ConfigPathsIncludesExistingVariants(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cnPath := filepath.Join(home, ".qoder-cn", "settings.json")
	intlPath := filepath.Join(home, ".qoder", "settings.json")

	if got := (model.QoderTarget{}).ConfigPaths(home); !slices.Equal(got, []string{cnPath}) {
		t.Fatalf("expected CN fallback path, got %v", got)
	}

	if err := os.MkdirAll(filepath.Dir(cnPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cnPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := (model.QoderTarget{}).ConfigPaths(home); !slices.Equal(got, []string{cnPath}) {
		t.Fatalf("expected CN settings path, got %v", got)
	}

	if err := os.MkdirAll(filepath.Dir(intlPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(intlPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := (model.QoderTarget{}).ConfigPaths(home); !slices.Equal(got, []string{intlPath, cnPath}) {
		t.Fatalf("expected both settings paths, got %v", got)
	}
}

// 两个客户端都初始化时，导出按 ConfigPaths 逐个写入：哪份配置都不能遗漏 provider。
func TestQoderTarget_WritesAllExistingVariants(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for _, rel := range []string{".qoder/settings.json", ".qoder-cn/settings.json"} {
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	target := model.QoderTarget{}
	for _, path := range target.ConfigPaths(home) {
		if err := target.Write(path, "https://aris.example.com", "sk-test", qoderFixtureModels); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{".qoder/settings.json", ".qoder-cn/settings.json"} {
		root := readQoderSettings(t, filepath.Join(home, rel))
		findQoderProvider(t, root["providers"].(map[string]any))
	}
}

// 设置文件不存在时提示先启动一次 Qoder，不能凭空创建一份无效配置。
func TestQoderWrite_MissingSettingsFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".qoder-cn", "settings.json")
	err := (model.QoderTarget{}).Write(path, "https://aris.example.com", "sk-test", qoderFixtureModels)
	if err == nil || !strings.Contains(err.Error(), i18n.Text("launch Qoder", "启动 Qoder")) {
		t.Fatalf("expected missing-settings guidance, got %v", err)
	}
}

// 无既有 aris provider 时新建 qoder-custom-<uuid>，并保留 mcpServers 与其他 provider。
func TestQoderWrite_CreatesProvider(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings.json")
	existing := `{"mcpServers":{"docs":{"type":"http"}},"providers":{"other":{"baseUrl":"https://other.example.com"}}}`
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	target := model.QoderTarget{}
	if err := target.Write(path, "https://aris.example.com", "sk-test", qoderFixtureModels); err != nil {
		t.Fatal(err)
	}
	root := readQoderSettings(t, path)
	if _, ok := root["mcpServers"].(map[string]any); !ok {
		t.Fatalf("mcpServers must be preserved:\n%v", root)
	}
	providers := root["providers"].(map[string]any)
	if _, ok := providers["other"].(map[string]any); !ok {
		t.Fatalf("other providers must be preserved:\n%v", providers)
	}

	providerKey, provider := findQoderProvider(t, providers)
	if !strings.HasPrefix(providerKey, "qoder-custom-") {
		t.Fatalf("provider key must follow qoder-custom-<uuid>, got %s", providerKey)
	}
	if provider["baseUrl"] != "https://aris.example.com/api/openai/v1" {
		t.Fatalf("provider baseUrl mismatch: %v", provider["baseUrl"])
	}
	if provider["apiKey"] != "sk-test" {
		t.Fatalf("provider apiKey mismatch: %v", provider["apiKey"])
	}
	for key, want := range map[string]string{
		"type":     "openai-compatible",
		"protocol": "openai",
		"authType": "bearer",
		"model":    "omni",
	} {
		if provider[key] != want {
			t.Fatalf("provider %s must be %q, got %v", key, want, provider[key])
		}
	}

	entries := provider["models"].([]any)
	if len(entries) != len(qoderFixtureModels) {
		t.Fatalf("expected %d models, got %d:\n%v", len(qoderFixtureModels), len(entries), entries)
	}
	omni := entries[0].(map[string]any)
	if omni["model"] != "omni" || omni["displayName"] != "omni" {
		t.Fatalf("model identity mismatch: %v", omni)
	}
	if omni["contextWindow"] != float64(200000) || omni["maxOutputTokens"] != float64(32000) {
		t.Fatalf("model lengths mismatch: %v", omni)
	}
	caps := omni["capabilities"].(map[string]any)
	if caps["vision"] != true {
		t.Fatalf("image model must enable vision: %v", caps)
	}
	thinking := caps["thinking"].(map[string]any)
	if modes := thinking["modes"].([]any); len(modes) != 1 || modes[0] != "enabled" {
		t.Fatalf("thinking modes mismatch: %v", thinking["modes"])
	}
	if thinking["supportsEffort"] != true {
		t.Fatalf("thinking supportsEffort must be true: %v", thinking)
	}
	levels := thinking["supportedEffortLevels"].([]any)
	wantLevels := []string{"low", "high", "max"}
	if len(levels) != len(wantLevels) {
		t.Fatalf("effort levels must be filtered to Qoder-supported ones, got %v", levels)
	}
	for i, want := range wantLevels {
		if levels[i] != want {
			t.Fatalf("effort level %d must be %q, got %v", i, want, levels[i])
		}
	}

	plain := entries[1].(map[string]any)
	if plain["contextWindow"] != float64(128000) || plain["maxOutputTokens"] != float64(8192) {
		t.Fatalf("missing lengths must fall back to defaults: %v", plain)
	}
	plainCaps := plain["capabilities"].(map[string]any)
	if plainCaps["vision"] != false {
		t.Fatalf("text-only model must not enable vision: %v", plainCaps)
	}
	if _, ok := plainCaps["thinking"]; ok {
		t.Fatalf("model without supported efforts must omit thinking: %v", plainCaps)
	}

	// 幂等：重复导出不新建第二个 provider，也不重复追加模型。
	if err := target.Write(path, "https://aris.example.com", "sk-test", qoderFixtureModels); err != nil {
		t.Fatal(err)
	}
	root = readQoderSettings(t, path)
	providers = root["providers"].(map[string]any)
	if len(providers) != 2 {
		t.Fatalf("re-export must reuse provider, got %d providers:\n%v", len(providers), providers)
	}
	_, provider = findQoderProvider(t, providers)
	if entries := provider["models"].([]any); len(entries) != len(qoderFixtureModels) {
		t.Fatalf("re-export must not duplicate models, got %d", len(entries))
	}
}

// baseUrl 已指向本网关的既有 provider 原地刷新：连接字段与同名模型更新，用户自加模型与默认模型保留。
func TestQoderWrite_ReusesProviderByBaseURL(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings.json")
	existing := `{"providers":{"qoder-custom-abc":{"baseUrl":"https://aris.example.com/api/openai/v1/",` +
		`"apiKey":"old-key","model":"gpt-4o","models":[` +
		`{"model":"gpt-4o","displayName":"stale"},{"model":"mine","displayName":"Mine"}]}}}`
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	models := []api.ClientModel{
		{Alias: "gpt-4o", ContextLength: 128000, MaxOutputTokens: 16384, Capabilities: []string{"text", "image"}},
		{Alias: "sonnet", ContextLength: 1000000, MaxOutputTokens: 64000},
	}

	target := model.QoderTarget{}
	if err := target.Write(path, "https://aris.example.com", "sk-new", models); err != nil {
		t.Fatal(err)
	}
	root := readQoderSettings(t, path)
	providers := root["providers"].(map[string]any)
	if len(providers) != 1 {
		t.Fatalf("matching provider must be reused instead of creating a new one:\n%v", providers)
	}
	provider := providers["qoder-custom-abc"].(map[string]any)
	if provider["baseUrl"] != "https://aris.example.com/api/openai/v1" {
		t.Fatalf("baseUrl must be normalized and refreshed: %v", provider["baseUrl"])
	}
	if provider["apiKey"] != "sk-new" {
		t.Fatalf("apiKey must be refreshed: %v", provider["apiKey"])
	}
	if provider["model"] != "gpt-4o" {
		t.Fatalf("existing default model must be kept while still exported: %v", provider["model"])
	}

	entries := provider["models"].([]any)
	if len(entries) != 3 {
		t.Fatalf("expected refreshed + user + appended models, got %d:\n%v", len(entries), entries)
	}
	byName := map[string]map[string]any{}
	for _, entry := range entries {
		obj := entry.(map[string]any)
		byName[obj["model"].(string)] = obj
	}
	if byName["gpt-4o"]["displayName"] != "gpt-4o" || byName["gpt-4o"]["contextWindow"] != float64(128000) {
		t.Fatalf("exported model must be refreshed: %v", byName["gpt-4o"])
	}
	if byName["mine"]["displayName"] != "Mine" {
		t.Fatalf("user-added model must be preserved: %v", byName["mine"])
	}
	if _, ok := byName["sonnet"]; !ok {
		t.Fatalf("newly selected model must be appended: %v", byName)
	}
}

func TestQoderWrite_KeepsSelectedAnthropicDefault(t *testing.T) {
	t.Parallel()
	target := model.QoderTarget{}
	path := target.ConfigPaths(t.TempDir())[0]
	putConfig(t, path, `{"providers":{"qoder-custom-chat":{"baseUrl":"https://aris.example/api/anthropic",`+
		`"protocol":"anthropic","model":"sonnet","models":[{"model":"gpt-4o"},{"model":"sonnet"}]}}}`)
	for range 2 {
		if err := target.Write(path, gateway, "refreshed", fixtureModels); err != nil {
			t.Fatal(err)
		}
		providers := readQoderSettings(t, path)["providers"].(map[string]any)
		p := providers["qoder-custom-chat"].(map[string]any)
		if p["model"] != "sonnet" || p["protocol"] != "anthropic" || p["authType"] != "api-key" {
			t.Fatalf("unexpected default %v or protocol after refresh", p["model"])
		}
		if len(providers) != 1 || len(p["models"].([]any)) != 2 || p["apiKey"] != "refreshed" {
			t.Fatal("expected the existing connection and models to be refreshed in place")
		}
	}
}

// 既有默认模型已不在最终模型列表内时，默认模型回落为第一个选中别名。
func TestQoderWrite_DefaultModelFallsBackToSelection(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings.json")
	existing := `{"providers":{"qoder-custom-abc":{"baseUrl":"https://aris.example.com/api/openai/v1",` +
		`"model":"gone","models":[{"model":"mine","displayName":"Mine"}]}}}`
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := (model.QoderTarget{}).Write(path, "https://aris.example.com", "sk-test", qoderFixtureModels); err != nil {
		t.Fatal(err)
	}
	root := readQoderSettings(t, path)
	provider := root["providers"].(map[string]any)["qoder-custom-abc"].(map[string]any)
	if provider["model"] != "omni" {
		t.Fatalf("default model must fall back to first selection, got %v", provider["model"])
	}
	if entries := provider["models"].([]any); len(entries) != 3 {
		t.Fatalf("user-added model must be preserved alongside selection, got %d", len(entries))
	}
}

func readQoderSettings(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := sonic.Unmarshal(data, &root); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, data)
	}
	return root
}

func findQoderProvider(t *testing.T, providers map[string]any) (providerKey string, provider map[string]any) {
	t.Helper()
	for key, value := range providers {
		if !strings.HasPrefix(key, "qoder-custom-") {
			continue
		}
		obj, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("provider %s must be a JSON object", key)
		}
		return key, obj
	}
	t.Fatalf("qoder provider missing:\n%v", providers)
	return "", nil
}
