package model_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/model"
	"github.com/hcd233/aris-mass/internal/client/ui"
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
		_, err := plan.Apply("fake")
		if err == nil {
			t.Fatalf("accepted duplicate destination %s", alias)
		}
		if got := ui.ErrorMessage(err); !strings.Contains(got, i18n.Text("one provider per file", "每个文件只能选择一个服务商")) {
			t.Fatalf("missing localized duplicate destination hint: %s", got)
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

// 生成暂存名是复核原文件之后、移动旧备份之前的同步点。只在串行测试中替换 UUID 随机源。
type beforeBackup func()

func (f beforeBackup) Read(p []byte) (int, error) {
	f()
	clear(p)
	return len(p), nil
}

func TestExportRecoveryDiagnostics(t *testing.T) {
	for _, failure := range []string{"restore", "cleanup", "no previous backup", "restored"} {
		t.Run(failure, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			home, err := os.UserHomeDir()
			if err != nil {
				t.Fatal(err)
			}
			first := filepath.Join(home, ".qoder", "settings.json")
			second := filepath.Join(home, ".qoder-cn", "settings.json")
			backup := second + ".bak"
			putConfig(t, first, "{}")
			putConfig(t, second, "{}")
			if failure != "no previous backup" {
				putConfig(t, backup, "private-previous")
			}
			cs, err := model.InspectTarget(model.QoderTarget{}, home, gateway)
			if err != nil {
				t.Fatal(err)
			}
			uuid.SetRand(beforeBackup(func() {
				if _, err := os.Stat(first + ".bak"); os.IsNotExist(err) {
					return
				}
				// 非空目录既不能替换已写入的普通备份，也不能被 Remove 清理。
				if failure != "restored" {
					if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
					putConfig(t, filepath.Join(backup, "old"), "private-previous")
				}
				if failure == "restore" || failure == "restored" {
					if err := os.Rename(second, second+".original"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(second, 0o700); err != nil {
						t.Fatal(err)
					}
				}
			}))
			defer uuid.SetRand(nil)
			plan := model.ExportPlan{Connections: cs, Models: fixtureModels}
			if _, err = plan.Apply("private-key"); err == nil {
				t.Fatal("expected backup operation to fail")
			}
			got := ui.ErrorMessage(err)
			saved := filepath.Join(filepath.Dir(second), ".00000000-0000-4000-8000-000000000000")
			if failure == "restored" {
				if readFileString(t, backup) != "private-previous" || strings.Contains(got, saved) ||
					!strings.Contains(got, i18n.Text("write failed: ", "写入失败：")+second) || !strings.Contains(got, first) {
					t.Errorf("unclear partial failure after successful restore: %s", got)
				}
				return
			}
			if failure == "no previous backup" {
				if !strings.Contains(got, backup) || strings.Contains(got, saved) || readFileString(t, second) != "{}" {
					t.Errorf("incorrect backup location after failed cleanup: %s", got)
				}
				return
			}
			if readFileString(t, filepath.Join(saved, "old")) != "private-previous" ||
				readFileString(t, backup) != "{}" || !strings.Contains(readFileString(t, first), "private-key") {
				t.Fatal("unexpected recovery state")
			}
			for _, want := range []string{first, second, backup, saved} {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q in %q", want, got)
				}
			}
			if strings.Contains(got, "private-") || strings.Contains(got, "internal_error:") || strings.Contains(got, "not a directory") {
				t.Errorf("exposed underlying failure: %s", got)
			}
			if failure == "restore" {
				if !strings.Contains(got, i18n.Text("recovery path", "恢复路径")) || !strings.Contains(got, i18n.Text("write failed", "写入失败")) {
					t.Errorf("missing recovery hint: %s", got)
				}
			} else if !strings.Contains(readFileString(t, second), "private-key") ||
				!strings.Contains(got, i18n.Text("config written", "配置已写入")) ||
				!strings.Contains(got, i18n.Text("old backup retained", "旧备份保留")) || strings.Contains(got, i18n.Text("failed", "失败")) {
				t.Errorf("reported committed config as a failed write: %s", got)
			}
		})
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
