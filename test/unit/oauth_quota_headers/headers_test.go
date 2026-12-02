package oauth_quota_headers

import (
	"net/http"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/oauthquota"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func header(kv map[string]string) http.Header {
	h := http.Header{}
	for k, v := range kv {
		h.Set(k, v)
	}
	return h
}

func byKey(ws []vo.QuotaWindow) map[string]vo.QuotaWindow {
	out := map[string]vo.QuotaWindow{}
	for _, w := range ws {
		out[w.Key] = w
	}
	return out
}

// TestParseClaudeHeaders 利用率 0~1 换算为 0~100，重置时间为 Unix 秒，窗口时长按 5h/7d 填。
func TestParseClaudeHeaders(t *testing.T) {
	t.Parallel()
	ws := byKey(oauthquota.ParseQuotaHeaders(enum.EndpointAuthOAuthAnthropic, header(map[string]string{
		"anthropic-ratelimit-unified-5h-utilization": "0.42",
		"anthropic-ratelimit-unified-5h-reset":       "1796126400",
		"anthropic-ratelimit-unified-7d-utilization": "0.9",
		"anthropic-ratelimit-unified-7d-reset":       "1796600000",
	}), now))
	five, week := ws["five_hour"], ws["seven_day"]
	if five.UsedPercent != 42 || five.WindowMinutes != 300 || five.ResetsAt.Unix() != 1796126400 {
		t.Fatalf("five_hour = %+v", five)
	}
	if week.UsedPercent != 90 || week.WindowMinutes != 10080 {
		t.Fatalf("seven_day = %+v", week)
	}
}

// TestParseQuotaHeadersRequiresPairs 只给一半字段、非数字或非有限数时该窗口不更新，绝不写入 0% 覆盖探测值。
func TestParseQuotaHeadersRequiresPairs(t *testing.T) {
	t.Parallel()
	cases := []map[string]string{
		{"anthropic-ratelimit-unified-5h-utilization": "0.4"},
		{"anthropic-ratelimit-unified-5h-reset": "1796126400"},
		{"anthropic-ratelimit-unified-5h-utilization": "abc", "anthropic-ratelimit-unified-5h-reset": "1796126400"},
		{"anthropic-ratelimit-unified-5h-utilization": "NaN", "anthropic-ratelimit-unified-5h-reset": "1796126400"},
		{"anthropic-ratelimit-unified-5h-utilization": "-1", "anthropic-ratelimit-unified-5h-reset": "1796126400"},
	}
	for i, kv := range cases {
		if ws := oauthquota.ParseQuotaHeaders(enum.EndpointAuthOAuthAnthropic, header(kv), now); len(ws) != 0 {
			t.Fatalf("case %d: windows = %+v, want none", i, ws)
		}
	}
}

// TestParseClaudeRejected 窗口状态为 rejected 时按 100% 记。
func TestParseClaudeRejected(t *testing.T) {
	t.Parallel()
	ws := oauthquota.ParseQuotaHeaders(enum.EndpointAuthOAuthAnthropic, header(map[string]string{
		"anthropic-ratelimit-unified-7d-utilization": "0.97",
		"anthropic-ratelimit-unified-7d-reset":       "1796600000",
		"anthropic-ratelimit-unified-7d-status":      "rejected",
	}), now)
	if len(ws) != 1 || ws[0].UsedPercent != 100 {
		t.Fatalf("windows = %+v, want seven_day 100", ws)
	}
}

// TestParseCodexHeaders primary 取 reset-at，secondary 缺 reset-at 时由 reset-after-seconds 推算；缺窗口时长的不更新。
func TestParseCodexHeaders(t *testing.T) {
	t.Parallel()
	ws := byKey(oauthquota.ParseQuotaHeaders(enum.EndpointAuthOAuthOpenAI, header(map[string]string{
		"x-codex-primary-used-percent":          "12.5",
		"x-codex-primary-window-minutes":        "300",
		"x-codex-primary-reset-at":              "1796126400",
		"x-codex-secondary-used-percent":        "40",
		"x-codex-secondary-window-minutes":      "10080",
		"x-codex-secondary-reset-after-seconds": "3600",
	}), now))
	if p := ws["primary"]; p.UsedPercent != 12.5 || p.WindowMinutes != 300 || p.ResetsAt.Unix() != 1796126400 {
		t.Fatalf("primary = %+v", p)
	}
	if s := ws["secondary"]; s.UsedPercent != 40 || !s.ResetsAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("secondary = %+v", s)
	}

	noLength := oauthquota.ParseQuotaHeaders(enum.EndpointAuthOAuthOpenAI, header(map[string]string{
		"x-codex-primary-used-percent": "12.5",
		"x-codex-primary-reset-at":     "1796126400",
	}), now)
	if len(noLength) != 0 {
		t.Fatalf("missing window minutes: windows = %+v, want none", noLength)
	}
}

// TestParseCodexImageLimitIgnored x-codex-active-limit 指向图片额度时整组忽略；api_key 端点不解析。
func TestParseCodexImageLimitIgnored(t *testing.T) {
	t.Parallel()
	kv := map[string]string{
		"x-codex-active-limit":           "codex_image_generation",
		"x-codex-primary-used-percent":   "80",
		"x-codex-primary-window-minutes": "300",
		"x-codex-primary-reset-at":       "1796126400",
	}
	if ws := oauthquota.ParseQuotaHeaders(enum.EndpointAuthOAuthOpenAI, header(kv), now); len(ws) != 0 {
		t.Fatalf("image limit: windows = %+v, want none", ws)
	}
	if ws := oauthquota.ParseQuotaHeaders(enum.EndpointAuthAPIKey, header(kv), now); len(ws) != 0 {
		t.Fatalf("api_key: windows = %+v, want none", ws)
	}
}

// TestMergeWindowsKeepsOthers 合并只替换同 key 窗口，保留探测得到的其它窗口与 plan_type。
func TestMergeWindowsKeepsOthers(t *testing.T) {
	t.Parallel()
	snap := vo.QuotaSnapshot{PlanType: "max", Windows: []vo.QuotaWindow{
		{Key: "five_hour", UsedPercent: 10},
		{Key: "seven_day_sonnet", UsedPercent: 30},
	}}
	merged := snap.MergeWindows([]vo.QuotaWindow{{Key: "five_hour", UsedPercent: 55}, {Key: "seven_day", UsedPercent: 20}}, now)
	got := byKey(merged.Windows)
	if merged.PlanType != "max" || !merged.CapturedAt.Equal(now) || len(merged.Windows) != 3 {
		t.Fatalf("merged = %+v", merged)
	}
	if got["five_hour"].UsedPercent != 55 || got["seven_day_sonnet"].UsedPercent != 30 || got["seven_day"].UsedPercent != 20 {
		t.Fatalf("merged windows = %+v", merged.Windows)
	}
	if snap.Windows[0].UsedPercent != 10 {
		t.Fatal("MergeWindows 不得修改原快照")
	}
}
