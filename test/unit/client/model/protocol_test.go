package model_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/client/model"
)

const gateway = "https://aris.example"

func putConfig(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInspectTarget(t *testing.T) {
	for _, target := range model.Targets() {
		t.Run(target.Key(), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MINIMAX_DATA_DIR", filepath.Join(home, "profile"))
			path := target.ConfigPaths(home)[0]
			if target.Key() == "qoder" {
				putConfig(t, path, `{}`)
			}
			if target.Key() == "dsh" {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			got, err := model.InspectTarget(target, home, gateway)
			if err != nil || len(got) != 1 {
				t.Fatalf("inspect: %v (%d)", err, len(got))
			}
			want := "openai-completions"
			switch target.Key() {
			case "codex":
				want = "openai-responses"
			case "claude-code":
				want = "anthropic-messages"
			}
			if got[0].Changes(fixtureModels, "").Protocol != want {
				t.Errorf("want %s", want)
			}
			if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
				t.Error("preflight created backup")
			}
			if _, err := os.Stat(path); target.Key() != "qoder" && !os.IsNotExist(err) {
				t.Error("preflight created config")
			}
		})
	}
}

func TestProtocolChanges(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.PiTarget{}
	path := target.ConfigPaths(home)[0]
	putConfig(t, path, `{"providers":{"aris-proxy":{"api":"openai-responses","models":[{"id":"z"},{"id":"gpt-4o"},{"id":"a"}]}}}`)
	got, err := model.InspectTarget(target, home, gateway)
	if err != nil || len(got) != 1 {
		t.Fatalf("inspect: %v", err)
	}
	keep := got[0].Changes(fixtureModels, "")
	if keep.Protocol != "openai-responses" || keep.NeedsReview() {
		t.Fatal("lost current protocol")
	}
	change := got[0].Changes(fixtureModels, "anthropic-messages")
	if !change.NeedsReview() || !slices.Equal(change.Affected, []string{"a", "z"}) || len(change.Removed) != 0 {
		t.Fatalf("wrong change: %+v", change)
	}
	for _, text := range []string{
		`{"providers":{"aris-mass":{"api":"typo"}}}`,
		`{"providers":{"aris-mass":{"api":true}}}`,
		`{"providers":{"aris-mass":{"models":[{"id":"manual","api":"openai-responses"}]}}}`,
		`{"providers":{"aris-mass":{"models":[{"id":"manual","baseUrl":"https://other.example"}]}}}`,
	} {
		putConfig(t, path, text)
		if _, err := model.InspectTarget(target, home, gateway); err == nil {
			t.Fatal("unsafe connection accepted")
		}
		if readFileString(t, path) != text {
			t.Fatal("changed during inspection")
		}
	}
}
