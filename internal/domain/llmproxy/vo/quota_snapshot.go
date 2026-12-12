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
	ObservedAt    time.Time `json:"observed_at,omitzero"`
}

// QuotaSnapshot 一次额度探测的结果（持久化为 credentials.quota_snapshot 的 JSON）。
//
// Windows 恒为非 nil（空快照序列化为 []，避免前端 null 分支）。
type QuotaSnapshot struct {
	Windows     []QuotaWindow `json:"windows"`
	PlanType    string        `json:"plan_type"`
	CapturedAt  time.Time     `json:"captured_at"`
	LastProbeAt time.Time     `json:"last_probe_at,omitzero"` // 最近完整探测；旧快照和仅有响应头的快照未知。
}

// MergeWindows 以观测时间按 key 替换窗口，更旧的同 key 观测不回滚；未出现的窗口和 PlanType 保留。
//
// 响应头只带部分窗口（Claude 5h/7d、Codex primary/secondary），整体覆盖会抹掉
// 定时探测得到的 seven_day_sonnet 等窗口。
func (s QuotaSnapshot) MergeWindows(ws []QuotaWindow, at time.Time) QuotaSnapshot {
	observation := QuotaSnapshot{Windows: ws, CapturedAt: at}
	return s.mergeObservation(observation, false)
}

// MergeProbe 以完整探测校准窗口集合和方案，更晚的响应头读数仍然有效。
func (s QuotaSnapshot) MergeProbe(probe QuotaSnapshot) QuotaSnapshot {
	observation := probe
	return s.mergeObservation(observation, true)
}

func (s QuotaSnapshot) mergeObservation(observation QuotaSnapshot, full bool) QuotaSnapshot {
	at := observation.CapturedAt
	out := s
	out.Windows = slices.Clone(s.Windows)
	if out.Windows == nil {
		out.Windows = []QuotaWindow{}
	}
	// 旧 JSON 只有快照时间：先固定各旧窗口的水位，再合并本次观测。
	for i := range out.Windows {
		if out.Windows[i].ObservedAt.IsZero() {
			out.Windows[i].ObservedAt = s.CapturedAt
		}
	}
	if at.After(out.CapturedAt) {
		out.CapturedAt = at
	}
	// 探测同时确认其余窗口缺席；同一时刻以完整探测为准。
	probeWinsTie := !full && at.Equal(s.LastProbeAt) && !s.LastProbeAt.IsZero()
	if at.Before(s.LastProbeAt) || probeWinsTie {
		return out
	}
	if full {
		out.LastProbeAt = at
		if observation.PlanType != "" {
			out.PlanType = observation.PlanType
		}
		out.Windows = slices.DeleteFunc(out.Windows, func(w QuotaWindow) bool {
			if w.ObservedAt.After(at) {
				return false
			}
			return !slices.ContainsFunc(observation.Windows, func(seen QuotaWindow) bool { return seen.Key == w.Key })
		})
	}
	for _, w := range observation.Windows {
		w.ObservedAt = at
		i := slices.IndexFunc(out.Windows, func(x QuotaWindow) bool { return x.Key == w.Key })
		if i < 0 {
			out.Windows = append(out.Windows, w)
			continue
		}
		if !at.Before(out.Windows[i].ObservedAt) {
			out.Windows[i] = w
		}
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
