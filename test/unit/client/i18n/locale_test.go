package i18n_test

import (
	"testing"

	"github.com/hcd233/aris-mass/internal/client/i18n"
)

func TestResolve(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, override, preferred, all, messages, lang, want string
	}{
		{"c preference", "", "C", "", "", "zh_CN", "en"},
		{"system wins", "", "zh-Hans-CN", "", "", "en_US.UTF-8", "zh"},
		{"non chinese system wins", "", "ja-JP", "zh_CN", "", "", "en"},
		{"lc all wins", "", "", "C", "zh_TW", "zh", "en"},
		{"messages wins", "", "", "", "ZH_TW.UTF-8@variant", "en", "zh"},
		{"traditional", "", "", "", "", "zh_TW", "zh"},
		{"script", "", "", "", "", "zh-Hant-HK", "zh"},
		{"unknown", "", "", "", "", "zhx", "en"},
		{"posix", "", "", "", "POSIX", "zh", "en"},
		{"unset", "", "", "", "", "", "en"},
		{"explicit en", "en", "zh", "zh_CN", "zh", "zh", "en"},
		{"explicit zh", "ZH", "en", "C", "", "", "zh"},
		{"unknown override", "fr", "zh-Hans", "C", "", "", "zh"},
		{"malformed system", "", "(invalid)", "", "", "zh_CN", "zh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := i18n.Resolve(tc.override, tc.preferred, tc.all, tc.messages, tc.lang); got != tc.want {
				t.Fatalf("Resolve = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveOncePerProcess(t *testing.T) {
	t.Setenv("ARIS_LANG", "zh")
	first := i18n.Text("en", "zh")
	if first != "zh" {
		t.Fatalf("ARIS_LANG ignored: %s", first)
	}
	t.Setenv("ARIS_LANG", "en")
	if second := i18n.Text("en", "zh"); second != first {
		t.Fatalf("language changed from %s to %s", first, second)
	}
}
