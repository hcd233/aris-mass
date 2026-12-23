package clientcmd_e2e

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bytedance/sonic"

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
			"https://gateway.example",
			"test-key",
			[]api.ClientModel{{Alias: "demo"}},
		); err != nil {
			t.Fatal(err)
		}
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
