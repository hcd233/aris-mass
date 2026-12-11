package service

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// EndpointSink 订阅端点的沉底标记（被上游 429 后排到所在档末尾）。
// 实现在 infrastructure/cache，跨 Pod 共享；读写失败均 fail-open。
type EndpointSink interface {
	// Mark 记录端点刚被上游限流
	Mark(ctx context.Context, endpointID uint)
	// SunkAt 批量读取沉底时间；未沉底或读取失败的端点不在返回值中
	SunkAt(ctx context.Context, endpointIDs []uint) map[uint]time.Time
}

// EndpointLoad 订阅端点在本 Pod 的在途负载（实现在 transport 的 EndpointGuard）。
type EndpointLoad interface {
	// InFlight 当前在途请求数
	InFlight(endpointID uint) int
	// Full 在途请求数已达订阅并发上限
	Full(endpointID uint) bool
}

// QuotaRecorder 接收订阅端点响应头带回的额度窗口（实现负责节流与异步落库）。
type QuotaRecorder interface {
	Record(ctx context.Context, endpointID uint, windows []vo.QuotaWindow, observedAt time.Time)
}

// SchedulingSignals 订阅调度的信号来源；字段为 nil 时该信号不参与调度。
type SchedulingSignals struct {
	Sink EndpointSink
	Load EndpointLoad
	// Health 模型不可用证据（404）；nil 表示不启用。
	Health ModelHealth
}

// CandidateSched 订阅候选的调度快照；api_key 候选恒为零值。
type CandidateSched struct {
	// Quota 按候选上游模型解读的额度
	Quota vo.QuotaReading
	// SunkAt 最近一次被上游限流的时间；零值表示未沉底
	SunkAt time.Time
	// InFlight 本 Pod 的在途请求数
	InFlight int
	// Full 本 Pod 的在途请求数已达订阅并发上限
	Full bool
}

// Sunk 是否处于沉底期
func (s CandidateSched) Sunk() bool { return !s.SunkAt.IsZero() }

// Spent 额度是否已用尽
func (s CandidateSched) Spent() bool {
	return s.Quota.Known && s.Quota.Used >= constant.SubscriptionQuotaSpentPercent
}

// quotaTier 额度分级：0 未知（跑一次即可从响应头学到）、1 健康、2 偏低。用尽的候选不走这里。
func (s CandidateSched) quotaTier() int {
	switch {
	case !s.Quota.Known:
		return 0
	case s.Quota.Used < constant.SubscriptionQuotaLowPercent:
		return 1
	default:
		return 2
	}
}

// OrderSubscriptions 在每个 priority 档内按额度重排订阅候选（输入须已按 priority 升序分档）。
//
// 每档内：已沉底、已用尽的订阅候选移到档尾（沉底按时间先后，用尽按最近一次重置先后）；
// 其余订阅候选按「未满优先 → 额度分级 → 健康组比重置时间 / 偏低组比用量 → 在途数」
// 稳定排序后填回它们原来占据的位置，api_key 候选的位置与相对顺序不变。
func OrderSubscriptions(cands []Candidate) {
	for start := 0; start < len(cands); {
		end := start + 1
		for end < len(cands) && cands[end].Model.Priority() == cands[start].Model.Priority() {
			end++
		}
		orderTier(cands[start:end])
		start = end
	}
}

func orderTier(tier []Candidate) {
	head := make([]Candidate, 0, len(tier))
	var subs, sunk, spent []Candidate
	var slots []int
	for _, c := range tier {
		switch {
		case !c.Endpoint.AuthType().IsOAuth():
			head = append(head, c)
		case c.Sched.Spent():
			spent = append(spent, c)
		case c.Sched.Sunk():
			sunk = append(sunk, c)
		default:
			slots = append(slots, len(head))
			head = append(head, c)
			subs = append(subs, c)
		}
	}
	slices.SortStableFunc(subs, compareSubscriptions)
	for i, pos := range slots {
		head[pos] = subs[i]
	}
	slices.SortStableFunc(sunk, func(a, b Candidate) int { return a.Sched.SunkAt.Compare(b.Sched.SunkAt) })
	slices.SortStableFunc(spent, func(a, b Candidate) int { return compareKnownTimes(soonestRenewal(a), soonestRenewal(b)) })
	copy(tier, slices.Concat(head, sunk, spent))
}

func compareSubscriptions(a, b Candidate) int {
	sa, sb := a.Sched, b.Sched
	order := cmp.Or(compareFalseFirst(sa.Full, sb.Full), cmp.Compare(sa.quotaTier(), sb.quotaTier()))
	if order != 0 {
		return order
	}
	switch sa.quotaTier() {
	case 1:
		order = compareRenewals(sa.Quota.Renewals, sb.Quota.Renewals)
	case 2:
		order = cmp.Compare(sa.Quota.Used, sb.Quota.Used)
	}
	return cmp.Or(order, cmp.Compare(sa.InFlight, sb.InFlight))
}

// compareRenewals 从最大的窗口起逐个比较重置时间（截到整小时，几分钟的差异不重排），
// 先重置的在前：它剩下的额度在重置时会作废。
func compareRenewals(a, b []time.Time) int {
	for k := range max(len(a), len(b)) {
		var x, y time.Time
		if k < len(a) {
			x = a[k].Truncate(time.Hour)
		}
		if k < len(b) {
			y = b[k].Truncate(time.Hour)
		}
		if order := compareKnownTimes(x, y); order != 0 {
			return order
		}
	}
	return 0
}

// compareKnownTimes 早的在前，零值（未知）排在已知之后。
func compareKnownTimes(x, y time.Time) int {
	switch {
	case x.Equal(y):
		return 0
	case x.IsZero():
		return 1
	case y.IsZero():
		return -1
	default:
		return x.Compare(y)
	}
}

func compareFalseFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// soonestRenewal 候选最近的一次已知重置时间；全部未知时为零值。
func soonestRenewal(c Candidate) time.Time {
	var soonest time.Time
	for _, t := range c.Sched.Quota.Renewals {
		if !t.IsZero() && (soonest.IsZero() || t.Before(soonest)) {
			soonest = t
		}
	}
	return soonest
}
