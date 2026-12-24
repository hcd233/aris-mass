package model_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/client/model"
)

func TestProtocolRoundTrip(t *testing.T) {
	for _, target := range []model.Target{model.PiTarget{}, model.OpenCodeTarget{}, model.MiniMaxCodeTarget{}, model.DSHTarget{}} {
		t.Run(target.Key(), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MINIMAX_DATA_DIR", filepath.Join(home, "profile"))
			path := target.ConfigPaths(home)[0]
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, protocol := range []string{"openai-responses", "anthropic-messages", "openai-completions"} {
				conns, err := model.InspectTarget(target, home, gateway)
				if err != nil || len(conns) != 1 {
					t.Fatalf("reading: %v", err)
				}
				plan := model.ExportPlan{Connections: conns, Models: fixtureModels[:1], Protocol: protocol}
				if _, err := plan.Apply("fake"); err != nil {
					t.Fatal(err)
				}
				if err := target.Write(path, gateway, "refreshed", fixtureModels); err != nil {
					t.Fatal(err)
				}
				after, err := model.InspectTarget(target, home, gateway)
				if err != nil || len(after) != 1 || after[0].Current != protocol {
					t.Fatalf("failed to retain %s: %v", protocol, err)
				}
				text := readFileString(t, path)
				base := gateway + "/api/openai/v1"
				if protocol == "anthropic-messages" {
					base = gateway + "/api/anthropic"
					if target.Key() == "opencode" {
						base += "/v1"
					}
				}
				if !strings.Contains(text, base) || !strings.Contains(text, "sonnet") {
					t.Fatalf("wrong URL or model: %s", protocol)
				}
				if target.Key() == "opencode" {
					adapter := map[string]string{"openai-completions": "@ai-sdk/openai-compatible", "openai-responses": "@ai-sdk/openai", "anthropic-messages": "@ai-sdk/anthropic"}[protocol]
					if !strings.Contains(text, `"`+adapter+`"`) {
						t.Error("wrong adapter")
					}
					if protocol == "anthropic-messages" && strings.Contains(text, "Bearer ") {
						t.Error("obsolete bearer header")
					}
				} else if !strings.Contains(text, protocol) {
					t.Fatal("wrong api field")
				}
			}
		})
	}
}

func TestProtocolRoundTripModernOpenCode(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.OpenCodeTarget{}
	path := target.ConfigPaths(home)[0]
	putConfig(t, path, `{"providers":{"aris-mass":{"package":"@opencode/ai/providers/openai-compatible/responses","settings":{"timeout":5000},"models":{"mine":{}}}}}`)
	if err := target.Write(path, gateway, "test", fixtureModels); err != nil {
		t.Fatal(err)
	}
	text := readFileString(t, path)
	for _, token := range []string{"/responses", `"capabilities"`, `"mine"`, `"timeout"`, `"gpt-4o"`} {
		if !strings.Contains(text, token) {
			t.Errorf("missing %s", token)
		}
	}
	if strings.Contains(text, `"provider":`) || strings.Contains(text, `"npm"`) {
		t.Error("mixed config formats")
	}
}

func TestQoderSameGatewayRequiresChoice(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.QoderTarget{}
	path := target.ConfigPaths(home)[0]
	data := `{"providers":{"qoder-custom-b":{"baseUrl":"https://aris.example/api/openai/v1"},"qoder-custom-a":{"baseUrl":"https://aris.example/api/openai/v1"}}}`
	putConfig(t, path, data)
	conns, err := model.InspectTarget(target, home, gateway)
	if err != nil || len(conns) != 2 || conns[0].ID != "qoder-custom-a" {
		t.Fatalf("missing choices: %v", err)
	}
	if target.Write(path, gateway, "test", fixtureModels) == nil || readFileString(t, path) != data {
		t.Fatal("updated ambiguous provider")
	}
}

func TestQoderProtocolRoundTrip(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := model.QoderTarget{}
	one := filepath.Join(home, ".qoder", "settings.json")
	two := filepath.Join(home, ".qoder-cn", "settings.json")
	putConfig(t, one, `{"providers":{"qoder-custom-first":{"baseUrl":"https://aris.example/api/openai/v1","protocol":"openai-responses"}}}`)
	putConfig(t, two, `{}`)
	for _, request := range []string{"", "anthropic-messages", "openai-responses", "openai-completions"} {
		connections, err := model.InspectTarget(target, home, gateway)
		if err != nil || len(connections) != 2 {
			t.Fatalf("missing variants: %v", err)
		}
		plan := model.ExportPlan{Connections: connections, Models: fixtureModels, Protocol: request}
		if _, err := plan.Apply("fake"); err != nil {
			t.Fatal(err)
		}
		for i, path := range []string{one, two} {
			data := readFileString(t, path)
			wire, auth, base := "openai", "bearer", "/api/openai/v1"
			if request == "openai-responses" || request == "" && i == 0 {
				wire = "openai-responses"
			}
			if request == "anthropic-messages" {
				wire, auth, base = "anthropic", "api-key", "/api/anthropic"
			}
			if !strings.Contains(data, `"protocol":"`+wire+`"`) || !strings.Contains(data, `"authType":"`+auth+`"`) || !strings.Contains(data, `"baseUrl":"`+gateway+base+`"`) {
				t.Errorf("wrong qoder mapping: %s", wire)
			}
			if strings.Count(data, "qoder-custom-") != 1 {
				t.Fatal("duplicated provider")
			}
		}
	}
}

func TestMiniMaxCodeManualIDNeedsChoiceAfterSwitch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", home)
	target := model.MiniMaxCodeTarget{}
	path := target.ConfigPaths(home)[0]
	putConfig(t, path, `custom_provider:
  manual: {api: openai-completions, options: {baseURL: https://aris.example/api/openai/v1}}`)
	cs, err := model.InspectTarget(target, home, gateway)
	if err != nil {
		t.Fatal(err)
	}
	plan := model.ExportPlan{Connections: cs, Models: fixtureModels, Protocol: "openai-responses"}
	if _, err := plan.Apply("test"); err != nil {
		t.Fatal(err)
	}
	after, err := model.InspectTarget(target, home, gateway)
	if err != nil || len(after) != 1 || after[0].ID != "manual" || after[0].Current != "openai-responses" {
		t.Fatal("manual ID lost")
	}
	if target.Write(path, gateway, "fake", fixtureModels) == nil {
		t.Error("should not automatically take over manual ID")
	}
}
