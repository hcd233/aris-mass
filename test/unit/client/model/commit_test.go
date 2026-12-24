package model_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/client/model"
)

func TestExportPreflight(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	first := filepath.Join(home, ".qoder", "settings.json")
	second := filepath.Join(home, ".qoder-cn", "settings.json")
	putConfig(t, first, "{}")
	putConfig(t, second, "{}")
	putConfig(t, first+".bak", "original backup")
	connections, err := model.InspectTarget(model.QoderTarget{}, home, gateway)
	if err != nil {
		t.Fatal(err)
	}
	plan := model.ExportPlan{Connections: connections, Models: fixtureModels}
	putConfig(t, second, `{"providers":{}}`)
	if _, err := plan.Apply("fake"); err == nil {
		t.Fatal("stale second file accepted")
	}
	if readFileString(t, first) != "{}" || readFileString(t, first+".bak") != "original backup" {
		t.Error("first file modified")
	}
	putConfig(t, second, "{}")
	backups, err := plan.Apply("fake")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(backups, []string{first + ".bak", second + ".bak"}) {
		t.Fatal("incorrect reported backups")
	}
	for _, path := range append(backups, first, second) {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Error("file not private")
		}
	}
}

func TestBackupFailure(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.QoderTarget{}
	first := filepath.Join(home, ".qoder", "settings.json")
	second := filepath.Join(home, ".qoder-cn", "settings.json")
	putConfig(t, first, "{}")
	putConfig(t, first+".bak", "previous")
	putConfig(t, second, "{}")
	cs, err := model.InspectTarget(target, home, gateway)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(second+".bak", 0o700); err != nil {
		t.Fatal(err)
	}
	plan := model.ExportPlan{Connections: cs, Models: fixtureModels}
	if _, err := plan.Apply("fake"); err == nil {
		t.Fatal("unwritable backup ignored")
	}
	if readFileString(t, first) != "{}" || readFileString(t, first+".bak") != "previous" {
		t.Error("changed before all backups checked")
	}
}

func TestExportPreflightDSH(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.DSHTarget{}
	path := target.ConfigPaths(home)[0]
	cred := filepath.Join(home, ".dsh", ".credentials.yaml")
	putConfig(t, path, dshPatchFixture)
	putConfig(t, cred, dshCredentialsFixture)
	cs, err := model.InspectTarget(target, home, gateway)
	if err != nil {
		t.Fatal(err)
	}
	ch := cs[0].Changes(fixtureModels, "")
	if !ch.NeedsReview() || !slices.Equal(ch.Removed, []string{"stale-model"}) {
		t.Fatal("missing removal")
	}
	plan := model.ExportPlan{Connections: cs, Models: fixtureModels}
	putConfig(t, path, strings.Replace(dshPatchFixture, "config:\n    providers:", "config: [", 1))
	if _, err := plan.Apply("fake"); err == nil {
		t.Fatal("accepted broken patch")
	}
	if readFileString(t, cred) != dshCredentialsFixture {
		t.Fatal("changed credentials before review")
	}
	if _, err := os.Stat(cred + ".bak"); !os.IsNotExist(err) {
		t.Error("created credential backup")
	}
	putConfig(t, path, dshPatchFixture)
	putConfig(t, cred, "version: 1\n")
	if _, err := plan.Apply("fake"); err == nil {
		t.Fatal("stale credential accepted")
	}
}
