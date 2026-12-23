package clientcmd_e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bytedance/sonic"
	"gopkg.in/yaml.v3"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/model"
)

func TestMiniMaxCodeExportAndStatus(t *testing.T) {
	home := t.TempDir()
	dataDir := filepath.Join(home, "profile")
	binary := buildClient(t, projectRoot(t), "")
	t.Setenv("HOME", home)
	t.Setenv("MINIMAX_DATA_DIR", dataDir)
	t.Setenv("MAVIS_DATA_DIR", filepath.Join(home, "legacy"))
	t.Setenv("ARIS_NO_UPDATE_CHECK", "1")

	help, err := exec.CommandContext(t.Context(), binary, "model", "export", "--help").Output()
	if err != nil || !strings.Contains(string(help), "minimax-code") {
		t.Errorf("export help missing minimax-code: %v\n%s", err, help)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "fixtures/minimax_models.json")
	}))
	defer server.Close()
	models, err := api.New(server.URL, "test-key", server.Client()).ListModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range model.Targets() {
		if target.Label() != "MiniMax Code" {
			continue
		}
		path := target.ConfigPaths(home)[0]
		if path != filepath.Join(dataDir, "config.yaml") {
			t.Fatalf("wrong profile: %s", path)
		}
		if err := target.Write(
			path,
			server.URL,
			"test-key",
			models,
		); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Providers map[string]struct {
			Models map[string]struct {
				Source     string `yaml:"configuration_source"`
				Modalities struct {
					Input []string `yaml:"input"`
				} `yaml:"modalities"`
				Thinking struct {
					Efforts []string `yaml:"effortOptions"`
				} `yaml:"thinking"`
			} `yaml:"models"`
		} `yaml:"custom_provider"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	demo := cfg.Providers["aris-mass"].Models["demo"]
	if demo.Source != "manual" || !slices.Equal(demo.Modalities.Input, []string{"text", "image", "video"}) ||
		!slices.Equal(demo.Thinking.Efforts, []string{"low", "high", "max"}) {
		t.Fatalf("missing explicit model capabilities: %+v", demo)
	}

	out, err := exec.CommandContext(t.Context(), binary, "status", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Providers []string `json:"providersFound"`
	}
	if err := sonic.Unmarshal(out, &report); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(report.Providers, "minimax-code") {
		t.Fatalf("exported profile missing from status: %s", out)
	}
}
