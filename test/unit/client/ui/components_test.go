package ui

import (
	"net/url"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	clientui "github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func init() {
	// 强制无色彩渲染，保证 golden 输出确定
	lipgloss.SetColorProfile(termenv.Ascii)
}

func TestErrorMessage(t *testing.T) {
	t.Parallel()
	external := &url.Error{
		Op: "GET", URL: "https://example.invalid/?key=private", Err: ierr.New(ierr.ErrValidation, "private-response"),
	}
	if got := clientui.ErrorMessage(external); got != i18n.Text("Command failed.", "命令执行失败。") {
		t.Fatalf("unexpected external detail: %q", got)
	}
	if got := clientui.ErrorMessage(ierr.Wrap(ierr.ErrInternal, external, "local: hint")); got != "local: hint" {
		t.Fatalf("expected only trusted context: %q", got)
	}
}

func TestStepHeader(t *testing.T) {
	t.Parallel()
	got := clientui.StepHeader(1, 4, "Connect to server")
	want := "[1/4] Connect to server"
	if got != want {
		t.Fatalf("StepHeader = %q, want %q", got, want)
	}
}

func TestSectionTitle(t *testing.T) {
	t.Parallel()
	got := clientui.SectionTitle("Server")
	want := "◆ Server"
	if got != want {
		t.Fatalf("SectionTitle = %q, want %q", got, want)
	}
}

func TestCheckRowWithDetail(t *testing.T) {
	t.Parallel()
	got := clientui.CheckRowOK("https://aris.example.com", "reachable (42ms)")
	want := "✓ https://aris.example.com · reachable (42ms)"
	if got != want {
		t.Fatalf("CheckRowOK = %q, want %q", got, want)
	}
}

func TestCheckRowWithoutDetail(t *testing.T) {
	t.Parallel()
	got := clientui.CheckRowFail("Server", "")
	want := "✗ Server"
	if got != want {
		t.Fatalf("CheckRowFail = %q, want %q", got, want)
	}
}

func TestCheckRowWarn(t *testing.T) {
	t.Parallel()
	got := clientui.CheckRowWarn("Hooks", "7/10 registered")
	want := "! Hooks · 7/10 registered"
	if got != want {
		t.Fatalf("CheckRowWarn = %q, want %q", got, want)
	}
}

func TestSummaryPanel(t *testing.T) {
	t.Parallel()
	got := clientui.SummaryPanel(
		"Configuration completed",
		"Config: /tmp/x",
	)
	want := "╭─────────────────────────╮\n" +
		"│ Configuration completed │\n" +
		"│ Config: /tmp/x          │\n" +
		"╰─────────────────────────╯"
	if got != want {
		t.Fatalf("SummaryPanel =\n%s\nwant:\n%s", got, want)
	}
}

func TestHuhThemeNotNil(t *testing.T) {
	t.Parallel()
	if clientui.HuhTheme() == nil {
		t.Fatal("HuhTheme returned nil")
	}
}
