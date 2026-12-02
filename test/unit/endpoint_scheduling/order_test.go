package endpoint_scheduling

import (
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

var base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// mk 构造一个候选：oauth=true 时为订阅端点并带调度快照。
func mk(t *testing.T, id uint, name string, oauth bool, priority int, sched service.CandidateSched) service.Candidate {
	t.Helper()
	auth := enum.EndpointAuthAPIKey
	apiKey := "k"
	if oauth {
		auth, apiKey = enum.EndpointAuthOAuthAnthropic, ""
	}
	ep, err := aggregate.CreateEndpoint(id, name, "", "https://a.example.com", apiKey, false, false, true, false, auth)
	if err != nil {
		t.Fatalf("CreateEndpoint: %v", err)
	}
	m, err := aggregate.CreateModel(id, "alias", "claude-opus-4", id, true, 1, 1, []enum.InputModality{enum.InputModalityText})
	if err != nil {
		t.Fatalf("CreateModel: %v", err)
	}
	if err := m.SetScheduling(priority, 1); err != nil {
		t.Fatalf("SetScheduling: %v", err)
	}
	return service.Candidate{Endpoint: ep, Model: m, Sched: sched}
}

func healthy(used float64, renewals ...time.Time) service.CandidateSched {
	return service.CandidateSched{Quota: vo.QuotaReading{Known: true, Used: used, Renewals: renewals}}
}

func names(cands []service.Candidate) []string {
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.Endpoint.Name()
	}
	return out
}

func assertOrder(t *testing.T, cands []service.Candidate, want ...string) {
	t.Helper()
	got := names(cands)
	if len(got) != len(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

// TestOrderSubscriptionsKeepsAPIKeySlots 混合档：api_key 的位置与相对顺序不变，订阅候选只在自己的位置间重排。
func TestOrderSubscriptionsKeepsAPIKeySlots(t *testing.T) {
	t.Parallel()
	cands := []service.Candidate{
		mk(t, 1, "api-a", false, 0, service.CandidateSched{}),
		mk(t, 2, "sub-late", true, 0, healthy(10, base.Add(72*time.Hour))),
		mk(t, 3, "api-b", false, 0, service.CandidateSched{}),
		mk(t, 4, "sub-soon", true, 0, healthy(10, base.Add(24*time.Hour))),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "api-a", "sub-soon", "api-b", "sub-late")
}

// TestOrderSubscriptionsUnknownFirst 未探测过额度的账号排在健康账号前面（跑一次就能从响应头学到），而不是被当成用尽。
func TestOrderSubscriptionsUnknownFirst(t *testing.T) {
	t.Parallel()
	cands := []service.Candidate{
		mk(t, 1, "known", true, 0, healthy(5, base.Add(time.Hour))),
		mk(t, 2, "unknown", true, 0, service.CandidateSched{}),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "unknown", "known")
}

// TestOrderSubscriptionsRenewalOrder 健康组先比最大窗口的重置时间（截到小时），同一小时再比下一个窗口。
func TestOrderSubscriptionsRenewalOrder(t *testing.T) {
	t.Parallel()
	cands := []service.Candidate{
		mk(t, 1, "week-late", true, 0, healthy(10, base.Add(96*time.Hour), base.Add(time.Hour))),
		mk(t, 2, "week-soon-5h-late", true, 0, healthy(10, base.Add(48*time.Hour+10*time.Minute), base.Add(4*time.Hour))),
		mk(t, 3, "week-soon-5h-soon", true, 0, healthy(10, base.Add(48*time.Hour+20*time.Minute), base.Add(2*time.Hour))),
		mk(t, 4, "renewal-unknown", true, 0, healthy(10, time.Time{})),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "week-soon-5h-soon", "week-soon-5h-late", "week-late", "renewal-unknown")
}

// TestOrderSubscriptionsFullAfterFree 已满的账号排在未满账号后面，只有全部满了才会在最优账号上排队。
func TestOrderSubscriptionsFullAfterFree(t *testing.T) {
	t.Parallel()
	full := healthy(10, base.Add(time.Hour))
	full.Full = true
	cands := []service.Candidate{
		mk(t, 1, "best-but-full", true, 0, full),
		mk(t, 2, "free-low", true, 0, healthy(95, base.Add(100*time.Hour))),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "free-low", "best-but-full")
}

// TestOrderSubscriptionsInFlightBreaksTie 额度与重置时间相同时，在途少的在前。
func TestOrderSubscriptionsInFlightBreaksTie(t *testing.T) {
	t.Parallel()
	busy := healthy(10, base.Add(time.Hour))
	busy.InFlight = 1
	cands := []service.Candidate{
		mk(t, 1, "busy", true, 0, busy),
		mk(t, 2, "idle", true, 0, healthy(10, base.Add(time.Hour))),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "idle", "busy")
}

// TestOrderSubscriptionsLowAfterHealthy 偏低（>=90）排在健康之后，偏低组内按用量升序。
func TestOrderSubscriptionsLowAfterHealthy(t *testing.T) {
	t.Parallel()
	cands := []service.Candidate{
		mk(t, 1, "low-96", true, 0, healthy(96, base.Add(time.Hour))),
		mk(t, 2, "low-91", true, 0, healthy(91, base.Add(time.Hour))),
		mk(t, 3, "healthy-late", true, 0, healthy(50, base.Add(100*time.Hour))),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "healthy-late", "low-91", "low-96")
}

// TestOrderSubscriptionsSunkAndSpentToTail 沉底与用尽的订阅候选进入所在档尾部（沉底在前，按时间先后）；api_key 不受沉底影响。
func TestOrderSubscriptionsSunkAndSpentToTail(t *testing.T) {
	t.Parallel()
	sunkEarly := healthy(10, base.Add(time.Hour))
	sunkEarly.SunkAt = base
	sunkLate := healthy(10, base.Add(time.Hour))
	sunkLate.SunkAt = base.Add(time.Minute)
	cands := []service.Candidate{
		mk(t, 1, "spent", true, 0, healthy(99, base.Add(time.Hour))),
		mk(t, 2, "sunk-late", true, 0, sunkLate),
		mk(t, 3, "api", false, 0, service.CandidateSched{SunkAt: base}),
		mk(t, 4, "sunk-early", true, 0, sunkEarly),
		mk(t, 5, "fine", true, 0, healthy(10, base.Add(time.Hour))),
		mk(t, 6, "next-tier", false, 1, service.CandidateSched{}),
	}
	service.OrderSubscriptions(cands)
	assertOrder(t, cands, "api", "fine", "sunk-early", "sunk-late", "spent", "next-tier")
}
