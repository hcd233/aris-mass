package oauthquota

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// headerWindow 一个额度窗口在响应头里的字段名与在快照中的 key/时长。
type headerWindow struct {
	key          string
	minutes      int
	used         string
	reset        string
	status       string
	resetAfter   string
	windowLength string
}

var claudeHeaderWindows = []headerWindow{
	{key: constant.OAuthQuotaWindowFiveHour, minutes: constant.OAuthQuotaWindowFiveHourMinutes,
		used: constant.AnthropicRateLimit5hUtilization, reset: constant.AnthropicRateLimit5hReset, status: constant.AnthropicRateLimit5hStatus},
	{key: constant.OAuthQuotaWindowSevenDay, minutes: constant.OAuthQuotaWindowSevenDayMinutes,
		used: constant.AnthropicRateLimit7dUtilization, reset: constant.AnthropicRateLimit7dReset, status: constant.AnthropicRateLimit7dStatus},
}

var codexHeaderWindows = []headerWindow{
	{key: constant.OAuthQuotaWindowPrimary, used: constant.CodexPrimaryUsedPercent, reset: constant.CodexPrimaryResetAt,
		resetAfter: constant.CodexPrimaryResetAfterSeconds, windowLength: constant.CodexPrimaryWindowMinutes},
	{key: constant.OAuthQuotaWindowSecondary, used: constant.CodexSecondaryUsedPercent, reset: constant.CodexSecondaryResetAt,
		resetAfter: constant.CodexSecondaryResetAfterSeconds, windowLength: constant.CodexSecondaryWindowMinutes},
}

// ParseQuotaHeaders 从订阅端点的响应头解析额度窗口（UsedPercent 统一为 0~100）。
//
// 用量与重置时间必须成对出现，否则该窗口不更新——宁可缺失也不写入 0% 覆盖探测值。
// Claude：anthropic-ratelimit-unified-{5h,7d}-utilization（0~1）与 -reset（Unix 秒），
// 窗口状态为 rejected 时按 100% 记。Codex：x-codex-{primary,secondary}-used-percent（0~100）、
// -window-minutes 与 -reset-at（缺省时由 -reset-after-seconds 推算）；x-codex-active-limit
// 指向图片额度时这组头描述的是图片额度，整组忽略。
func ParseQuotaHeaders(authType enum.EndpointAuthType, h http.Header, now time.Time) []vo.QuotaWindow {
	switch authType {
	case enum.EndpointAuthOAuthAnthropic:
		return parseClaudeWindows(h)
	case enum.EndpointAuthOAuthOpenAI:
		if strings.Contains(strings.ToLower(h.Get(constant.CodexActiveLimit)), constant.CodexActiveLimitImageMarker) {
			return nil
		}
		return parseCodexWindows(h, now)
	default:
		return nil
	}
}

func parseClaudeWindows(h http.Header) []vo.QuotaWindow {
	var windows []vo.QuotaWindow
	for _, w := range claudeHeaderWindows {
		used, okUsed := headerNumber(h, w.used)
		reset, okReset := headerNumber(h, w.reset)
		if !okUsed || !okReset {
			continue
		}
		percent := used * constant.QuotaPercentScale
		if strings.EqualFold(strings.TrimSpace(h.Get(w.status)), constant.AnthropicRateLimitStatusRejected) {
			percent = constant.QuotaRejectedPercent
		}
		windows = append(windows, vo.QuotaWindow{
			Key:           w.key,
			UsedPercent:   percent,
			ResetsAt:      time.Unix(int64(math.Round(reset)), 0),
			WindowMinutes: w.minutes,
		})
	}
	return windows
}

func parseCodexWindows(h http.Header, now time.Time) []vo.QuotaWindow {
	var windows []vo.QuotaWindow
	for _, w := range codexHeaderWindows {
		used, okUsed := headerNumber(h, w.used)
		minutes, okMinutes := headerNumber(h, w.windowLength)
		if !okUsed || !okMinutes || minutes <= 0 {
			continue
		}
		var resetAt time.Time
		if at, ok := headerNumber(h, w.reset); ok {
			resetAt = time.Unix(int64(math.Round(at)), 0)
		} else if after, ok := headerNumber(h, w.resetAfter); ok {
			resetAt = now.Add(time.Duration(after * float64(time.Second)))
		} else {
			continue
		}
		windows = append(windows, vo.QuotaWindow{
			Key:           w.key,
			UsedPercent:   used,
			ResetsAt:      resetAt,
			WindowMinutes: int(math.Round(minutes)),
		})
	}
	return windows
}

// headerNumber 读取非负有限数；缺失、非数字、负数、NaN/Inf 均视为没有。
func headerNumber(h http.Header, name string) (float64, bool) {
	raw := strings.TrimSpace(h.Get(name))
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, constant.BitSize64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	return v, true
}
