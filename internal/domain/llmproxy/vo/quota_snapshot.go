package vo

import (
	"slices"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

// QuotaWindow 订阅窗口用量快照。
//
// Key 取值：Claude 侧 five_hour / seven_day / seven_day_sonnet；
// Codex 侧 primary（5h）/ secondary（7d）。前端按数组顺序渲染。
//
// UsedPercent 量纲固定为 0~100 百分比：Anthropic utilization 与 OpenAI used_percent
// 上游本就都是 0~100，provider 客户端只做原样透传，禁止再乘任何比例系数。
type QuotaWindow struct {
	Key           string    `json:"key"`
	UsedPercent   float64   `json:"used_percent"`
	ResetsAt      time.Time `json:"resets_at"`
	WindowMinutes int       `json:"window_minutes"`
}

// QuotaSnapshot 一次额度探测的结果（持久化为 credentials.quota_snapshot 的 JSON）。
//
// Windows 恒为非 nil（空快照序列化为 []，避免前端 null 分支）。
type QuotaSnapshot struct {
	Windows    []QuotaWindow `json:"windows"`
	PlanType   string        `json:"plan_type"`
	CapturedAt time.Time     `json:"captured_at"`
}

// MergeWindows 把一批窗口合并进快照：同 key 替换，其余窗口与 PlanType 保留，新 key 追加在末尾。
//
// 响应头只带部分窗口（Claude 5h/7d、Codex primary/secondary），整体覆盖会抹掉
// 定时探测得到的 seven_day_sonnet 等窗口。
func (s QuotaSnapshot) MergeWindows(ws []QuotaWindow, at time.Time) QuotaSnapshot {
	out := QuotaSnapshot{Windows: slices.Clone(s.Windows), PlanType: s.PlanType, CapturedAt: at}
	if out.Windows == nil {
		out.Windows = []QuotaWindow{}
	}
	for _, w := range ws {
		if i := slices.IndexFunc(out.Windows, func(x QuotaWindow) bool { return x.Key == w.Key }); i >= 0 {
			out.Windows[i] = w
			continue
		}
		out.Windows = append(out.Windows, w)
	}
	return out
}

// QuotaReading 从某个上游模型的视角解读订阅额度（调度用）。
type QuotaReading struct {
	// Known 至少有一个计入的窗口
	Known bool
	// Used 计入窗口的最大用量（0~100）
	Used float64
	// Renewals 计入窗口的下次重置时间，按窗口时长从大到小排列；未知为零值
	Renewals []time.Time
}

// ReadingFor 按上游模型解读快照：不带模型后缀的窗口总是计入，带后缀的窗口
// （如 seven_day_sonnet）只在模型名包含该后缀时计入；已过重置时间的窗口视为
// 已重置（用量 0，重置时间按窗口时长顺延）。
func (s QuotaSnapshot) ReadingFor(upstreamModel string, now time.Time) QuotaReading {
	model := strings.ToLower(upstreamModel)
	counted := make([]QuotaWindow, 0, len(s.Windows))
	for _, w := range s.Windows {
		if windowCountsFor(w.Key, model) {
			counted = append(counted, w)
		}
	}
	slices.SortStableFunc(counted, func(a, b QuotaWindow) int { return b.WindowMinutes - a.WindowMinutes })

	reading := QuotaReading{Known: len(counted) > 0, Renewals: make([]time.Time, 0, len(counted))}
	for _, w := range counted {
		used, renewal := w.UsedPercent, w.ResetsAt
		if !renewal.IsZero() && !now.Before(renewal) {
			used, renewal = 0, nextRenewal(renewal, w.WindowMinutes, now)
		}
		reading.Used = max(reading.Used, used)
		reading.Renewals = append(reading.Renewals, renewal)
	}
	return reading
}

// windowCountsFor 判断窗口是否计入该模型的额度（model 已小写）。
func windowCountsFor(key, model string) bool {
	if scope, ok := strings.CutPrefix(key, constant.QuotaScopedWindowPrefixSevenDay); ok {
		return strings.Contains(model, scope)
	}
	return true
}

// nextRenewal 已过期的重置时间按窗口时长顺延到 now 之后；窗口时长未知时返回零值（重置时间未知）。
func nextRenewal(resetAt time.Time, windowMinutes int, now time.Time) time.Time {
	if windowMinutes <= 0 {
		return time.Time{}
	}
	span := time.Duration(windowMinutes) * time.Minute
	periods := int64(now.Sub(resetAt)/span) + 1
	return resetAt.Add(time.Duration(periods) * span)
}
