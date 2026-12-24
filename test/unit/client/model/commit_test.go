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

func TestExportPreflightRejectsAliasedQoderFiles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := filepath.Join(home, ".qoder", "settings.json")
	putConfig(t, path, "{}")
	putConfig(t, path+".bak", "previous")
	if err := os.Symlink(filepath.Dir(path), filepath.Join(home, ".qoder-cn")); err != nil {
		t.Fatal(err)
	}
	connections, err := model.InspectTarget(model.QoderTarget{}, home, gateway)
	if err != nil || len(connections) != 2 {
		t.Fatalf("expected both Qoder paths: %v", err)
	}
	aliases := []string{connections[1].Path}
	// 不区分大小写的文件系统还可复现无软链、路径不同但目录相同的情况。
	alternate := filepath.Join(home, ".QODER", "settings.json")
	if _, err := os.Stat(alternate); err == nil {
		aliases = append(aliases, alternate)
	}
	for _, alias := range aliases {
		connections[1].Path = alias
		plan := model.ExportPlan{Connections: connections, Models: fixtureModels}
		if _, err := plan.Apply("fake"); err == nil {
			t.Fatalf("accepted duplicate destination %s", alias)
		}
		if readFileString(t, path) != "{}" || readFileString(t, path+".bak") != "previous" {
			t.Fatalf("modified original or backup before detecting duplicate %s", alias)
		}
	}
}

func TestExportPreflightDestinationNames(t *testing.T) {
	t.Parallel()
	connections, err := model.InspectTarget(model.PiTarget{}, t.TempDir(), gateway)
	if err != nil {
		t.Fatal(err)
	}
	first := connections[0]
	dir := filepath.Dir(first.Path)
	second := first
	second.Path = dir + "/./" + filepath.Base(first.Path)
	plan := model.ExportPlan{Connections: []model.Connection{first, second}, Models: fixtureModels}
	if _, err := plan.Apply("fake"); err == nil {
		t.Fatal("accepted duplicate paths in missing directory")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("preflight created the directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	plan.Connections[1].Path = filepath.Join(dir, "other.json")
	if _, err := plan.Apply("fake"); err != nil {
		t.Fatalf("distinct filenames in the same directory: %v", err)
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
