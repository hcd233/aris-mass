package model_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/model"
)

func keys(w *model.Wizard, inputs ...string) {
	special := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "space": tea.KeySpace, "down": tea.KeyDown, "up": tea.KeyUp, "ctrl+c": tea.KeyCtrlC}
	for _, input := range inputs {
		if key, ok := special[input]; ok {
			w.Update(tea.KeyMsg{Type: key})
			continue
		}
		w.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(input)})
	}
}

func TestWizardKeys(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := model.PiTarget{}.ConfigPaths(home)[0]
	const original = `{"providers":{"aris-mass":{"api":"openai-responses","models":[{"id":"not-selected"}]}}}`
	putConfig(t, path, original)
	w := model.NewWizard(home, gateway, fixtureModels)
	keys(w, "enter")
	if !strings.Contains(w.View(), i18n.Text("at least one", "至少选择一个模型")) {
		t.Fatal("empty selection went through")
	}
	keys(w, "down", "space", "/", "4O-2024", "enter", "space", "enter", "esc")
	if !strings.Contains(w.View(), i18n.Text("2 selected", "已选 2 个")) || strings.Contains(w.View(), "sonnet") {
		t.Fatalf("lost search or selection: %s", w.View())
	}
	keys(w, "enter", "down", "enter")
	if !strings.Contains(w.View(), i18n.Text("Current", "当前")) || !strings.Contains(w.View(), "/responses") {
		t.Fatal(w.View())
	}
	keys(w, "down")
	if !strings.Contains(w.View(), i18n.Text("Current", "当前")) || !strings.Contains(w.View(), "/messages") {
		t.Fatal(w.View())
	}
	keys(w, "enter")
	if !strings.Contains(w.View(), "not-selected") || !strings.Contains(w.View(), "[y/N]") {
		t.Fatal(w.View())
	}
	w.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true})
	if _, ok := w.Result(); ok {
		t.Fatal("paste authorized change")
	}
	keys(w, "enter")
	if _, ok := w.Result(); ok || !strings.Contains(w.View(), i18n.Text("Current", "当前")) {
		t.Fatal("enter was not safe")
	}
	keys(w, "enter", "esc", "enter", "Y")
	plan, ok := w.Result()
	if !ok || plan.Protocol != "anthropic-messages" || len(plan.Models) != 2 || plan.Models[0].Alias != "gpt-4o" {
		t.Fatal("selection or confirmation lost")
	}
	if readFileString(t, path) != original {
		t.Fatal("wizard wrote before commit")
	}
}

func TestWizardFixedAndCancel(t *testing.T) {
	t.Parallel()
	for i, name := range []string{"codex", "claude-code"} {
		w := model.NewWizard(t.TempDir(), gateway, fixtureModels)
		keys(w, "space", "enter", "down", "down")
		if i == 1 {
			keys(w, "down")
		}
		keys(w, "enter")
		plan, ok := w.Result()
		if !ok || len(plan.Connections) != 1 {
			t.Fatalf("did not skip %s", name)
		}
	}
	w := model.NewWizard(t.TempDir(), gateway, fixtureModels)
	keys(w, "space", "enter", "ctrl+c", "enter")
	if _, ok := w.Result(); ok {
		t.Fatal("committed after abort")
	}
}

func TestWizardView(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	models := []api.ClientModel{{Alias: "demo", UpstreamModel: "one-real", Capabilities: []string{"text"}}, {Alias: strings.Repeat("模型", 50) + "\n\x1b[31m", UpstreamModel: "two-real"}}
	w := model.NewWizard(t.TempDir(), gateway, models)
	if v := w.View(); !strings.Contains(v, "one-real") || strings.Contains(v, "two-real") {
		t.Fatalf("not focus-only: %s", v)
	}
	keys(w, "down")
	w.Update(tea.WindowSizeMsg{Width: 34, Height: 9})
	v := w.View()
	if strings.Contains(v, "\x1b") || !strings.Contains(v, "two-real") || strings.Contains(v, "one-real") {
		t.Fatal(v)
	}
	lines := strings.Split(v, "\n")
	if len(lines) > 9 {
		t.Fatal("too tall")
	}
	for _, line := range lines {
		if lipgloss.Width(line) > 34 {
			t.Fatalf("overflow %q", line)
		}
	}
	keys(w, "/", "absent")
	if !strings.Contains(w.View(), i18n.Text("No match", "没有匹配的模型")) {
		t.Fatal(w.View())
	}
}

func TestModelExportConfigError(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := model.PiTarget{}.ConfigPaths(home)[0]
	w := model.NewWizard(home, gateway, fixtureModels)
	keys(w, "space", "enter", "down", "enter", "enter")
	plan, ok := w.Result()
	if !ok {
		t.Fatal("default protocol not approved")
	}
	// 预览后配置损坏：解析器的错误可能带出同一行的凭据。
	const broken = `{"apiKey":private-fixture}`
	putConfig(t, path, broken)
	_, err := plan.Apply("test-key")
	if err == nil || !strings.Contains(err.Error(), i18n.Text("decode config file", "无法解析配置文件")) {
		t.Fatal("missing localized parse error")
	}
	if strings.Contains(err.Error(), "private-fixture") || readFileString(t, path) != broken {
		t.Fatal("invalid config leaked or overwritten")
	}
	w = model.NewWizard(home, gateway, fixtureModels)
	keys(w, "space", "enter", "down", "enter")
	if view := w.View(); !strings.Contains(view, "JSON") || strings.Contains(view, "validation:") || strings.Contains(view, "private-fixture") {
		t.Errorf("unsafe config preview: %q", view)
	}
}

func TestWizardDSHRemoval(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.DSHTarget{}
	path := target.ConfigPaths(home)[0]
	putConfig(t, path, dshPatchFixture)
	w := model.NewWizard(home, gateway, fixtureModels)
	keys(w, "space", "enter", "down", "down", "down", "down", "enter", "enter")
	if !strings.Contains(w.View(), "stale-model") || !strings.Contains(w.View(), i18n.Text("Remove ", "将移除")) {
		t.Fatal(w.View())
	}
	keys(w, "n", "ctrl+c")
	if _, err := os.Stat(filepath.Join(home, ".dsh", ".credentials.yaml")); !os.IsNotExist(err) {
		t.Fatal("cancellation created credentials")
	}
}
