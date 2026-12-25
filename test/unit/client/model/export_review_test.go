package model_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/model"
)

func TestRejectInconsistentProfiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", home)
	for _, test := range []struct {
		name   string
		target model.Target
		text   string
	}{
		{"unknown anthropic adapter", model.MiniMaxCodeTarget{}, `custom_provider:
  manual: {api: future, options: {baseURL: https://aris.example/api/anthropic}}`},
		{"mixed modern", model.OpenCodeTarget{}, `{"providers":{"aris-mass":{"npm":"unknown"}}}`},
		{"mixed legacy", model.OpenCodeTarget{}, `{"provider":{"aris-mass":{"package":"unknown"}}}`},
		{"modern with options", model.OpenCodeTarget{}, `{"providers":{"aris-mass":{` +
			`"package":"@opencode/ai/providers/openai-compatible","options":{"baseURL":"https://old.example","apiKey":"old"}}}}`},
		{"legacy with settings", model.OpenCodeTarget{}, `{"provider":{"aris-mass":{` +
			`"npm":"@ai-sdk/openai-compatible","settings":{"baseURL":"https://old.example","apiKey":"old"}}}}`},
		{"model overrides", model.MiniMaxCodeTarget{}, `custom_provider:
  aris-mass:
    api: openai-responses
    options: {baseURL: https://aris.example/api/openai/v1}
    models: {manual: {api: anthropic-messages}}`},
		{"address override", model.MiniMaxCodeTarget{}, `custom_provider:
  aris-mass:
    api: openai-responses
    options: {baseURL: https://aris.example/api/openai/v1}
    models: {manual: {baseURL: https://other.example}}`},
	} {
		path := test.target.ConfigPaths(home)[0]
		putConfig(t, path, test.text)
		putConfig(t, path+".bak", "previous")
		if _, err := model.InspectTarget(test.target, home, gateway); err == nil {
			t.Errorf("accepted %s", test.name)
		}
		if err := test.target.Write(path, gateway, "fake", fixtureModels); err == nil {
			t.Errorf("exported %s", test.name)
		}
		if readFileString(t, path) != test.text || readFileString(t, path+".bak") != "previous" {
			t.Errorf("changed config or backup for %s", test.name)
		}
	}
}

func TestBackupChangedAfterPreview(t *testing.T) {
	t.Parallel()
	for _, existing := range []bool{false, true} {
		home := t.TempDir()
		target := model.PiTarget{}
		path := target.ConfigPaths(home)[0]
		putConfig(t, path, "{}")
		if existing {
			putConfig(t, path+".bak", "before")
		}
		cs, err := model.InspectTarget(target, home, gateway)
		if err != nil {
			t.Fatal(err)
		}
		putConfig(t, path+".bak", "user edit")
		plan := model.ExportPlan{Connections: cs, Models: fixtureModels}
		if _, err := plan.Apply("test"); err == nil || readFileString(t, path+".bak") != "user edit" || readFileString(t, path) != "{}" {
			t.Errorf("overwrote backup (existing %v)", existing)
		}
	}
}

func TestQoderReadOnlyDirectory(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root ignores mode bits")
	}
	home := t.TempDir()
	one := filepath.Join(home, ".qoder", "settings.json")
	two := filepath.Join(home, ".qoder-cn", "settings.json")
	putConfig(t, one, "{}")
	putConfig(t, two, "{}")
	cs, err := model.InspectTarget(model.QoderTarget{}, home, gateway)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(two)
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // 临时目录须可进入，但不能创建备份
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // 恢复私有测试目录以便清理
			t.Error(err)
		}
	})
	plan := model.ExportPlan{Connections: cs, Models: fixtureModels}
	if _, err := plan.Apply("test"); err == nil || readFileString(t, one) != "{}" {
		t.Fatal("first config changed before checking second directory")
	}
}

func TestWizardKeepsChosenProvider(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := model.QoderTarget{}.ConfigPaths(home)[0]
	putConfig(t, path, `{"providers":{"qoder-custom-a":{"baseUrl":"https://aris.example/api/openai/v1"},"qoder-custom-b":{"baseUrl":"https://aris.example/api/openai/v1"}}}`)
	w := model.NewWizard(home, gateway, fixtureModels)
	keys(w, "space", "enter", "down", "down", "down", "down", "down", "enter", "down", "enter", "esc", "enter", "enter")
	plan, ok := w.Result()
	if !ok || plan.Connections[0].ID != "qoder-custom-b" {
		t.Fatal("lost selected provider after Esc")
	}
}

func TestWizardShortScreenAndNewID(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for _, dir := range []string{".qoder", ".qoder-cn"} {
		putConfig(t, filepath.Join(home, dir, "settings.json"), "{}")
	}
	w := model.NewWizard(home, gateway, fixtureModels)
	w.Update(tea.WindowSizeMsg{Width: 45, Height: 5})
	keys(w, "space")
	if !strings.Contains(w.View(), i18n.Text("1 selected", "已选 1 个")) || !strings.Contains(w.View(), "gpt-4o") {
		t.Errorf("lost count or cursor: %s", w.View())
	}
	keys(w, "enter", "down", "down", "down", "down", "down", "enter")
	if !strings.Contains(w.View(), "❯ OpenAI Chat") {
		t.Errorf("lost protocol focus: %s", w.View())
	}
	keys(w, "enter")
	plan, ok := w.Result()
	if !ok {
		t.Fatal("not approved")
	}
	if _, err := plan.Apply("fixture"); err != nil {
		t.Fatal(err)
	}
	for _, c := range plan.Connections {
		if !strings.HasPrefix(c.ID, "qoder-custom-") || !strings.Contains(readFileString(t, c.Path), c.ID) {
			t.Error("result missing provider ID")
		}
	}
}

func TestBackupRecoveryAfterStagingFailure(t *testing.T) {
	t.Parallel()
	// 既有文件名合法，但备份临时文件名加前后缀会超过本地文件系统的单段上限。
	path := filepath.Join(t.TempDir(), strings.Repeat("x", 246))
	putConfig(t, path, "{}")
	putConfig(t, path+".bak", "recover me")
	if err := (model.PiTarget{}).Write(path, gateway, "test", fixtureModels); err == nil {
		t.Fatal("expected overlong temporary file name")
	}
	if readFileString(t, path) != "{}" || readFileString(t, path+".bak") != "recover me" {
		t.Fatal("previous backup was not restored")
	}
}
