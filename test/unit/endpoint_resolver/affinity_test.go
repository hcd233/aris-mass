package endpoint_resolver

import (
	"context"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// fakeAffinity 内存亲和映射（key 为 alias|亲和键）。
type fakeAffinity struct {
	byKey map[string]service.AffinityRecord
}

func (f *fakeAffinity) Put(context.Context, uint, string, string, service.AffinityRecord, time.Duration) {
}

func (f *fakeAffinity) Get(_ context.Context, _ uint, alias, key string) (service.AffinityRecord, bool) {
	rec, ok := f.byKey[alias+"|"+key]
	return rec, ok
}

// fakeSink 内存沉底标记。
type fakeSink struct {
	sunk map[uint]time.Time
}

func (f *fakeSink) Mark(context.Context, uint) {}

func (f *fakeSink) SunkAt(_ context.Context, ids []uint) map[uint]time.Time {
	out := map[uint]time.Time{}
	for _, id := range ids {
		if at, ok := f.sunk[id]; ok {
			out[id] = at
		}
	}
	return out
}

func idsByName(t *testing.T, r service.EndpointResolver) map[string]uint {
	t.Helper()
	base, err := r.ResolveCandidates(context.Background(), 1, "gpt-4", nil)
	if err != nil {
		t.Fatalf("ResolveCandidates: %v", err)
	}
	out := map[string]uint{}
	for _, c := range base {
		out[c.Endpoint.Name()] = c.Endpoint.AggregateID()
	}
	return out
}

func TestResolveCandidatesAffinityFirst(t *testing.T) {
	t.Parallel()
	cands := []cand{
		{alias: "gpt-4", endpoint: "ep-a", priority: 0, weight: 1},
		{alias: "gpt-4", endpoint: "ep-b", priority: 0, weight: 1},
	}
	ids := idsByName(t, newTestResolver(t, cands...))
	aff := &fakeAffinity{byKey: map[string]service.AffinityRecord{"gpt-4|k1": {EndpointID: ids["ep-b"], Worth: 2048}}}
	r := newTestResolverWithAffinity(t, aff, cands...)

	got, outcome, err := r.ResolveCandidatesWithAffinity(context.Background(), 1, "gpt-4", service.AffinityHint{Key: "k1"}, nil)
	if err != nil {
		t.Fatalf("ResolveCandidatesWithAffinity: %v", err)
	}
	if got[0].Endpoint.Name() != "ep-b" || outcome != enum.AffinityOutcomeStick {
		t.Fatalf("first = %s outcome = %s, want ep-b stick", got[0].Endpoint.Name(), outcome)
	}

	// 亲和端点被 matcher 过滤时按序返回，不置顶
	got, outcome, err = r.ResolveCandidatesWithAffinity(context.Background(), 1, "gpt-4", service.AffinityHint{Key: "k1"}, func(ep *aggregate.Endpoint) bool {
		return ep.Name() != "ep-b"
	})
	if err != nil {
		t.Fatalf("filtered: %v", err)
	}
	if got[0].Endpoint.Name() == "ep-b" || outcome != enum.AffinityOutcomeMiss {
		t.Fatalf("filtered pin: first = %s outcome = %s, want not ep-b / miss", got[0].Endpoint.Name(), outcome)
	}

	// 空 key 等价 ResolveCandidates（不查亲和）
	got, outcome, err = r.ResolveCandidatesWithAffinity(context.Background(), 1, "gpt-4", service.AffinityHint{}, nil)
	if err != nil || len(got) != 2 || outcome != enum.AffinityOutcomeNone {
		t.Fatalf("empty key: len=%d outcome=%s err=%v", len(got), outcome, err)
	}

	// 亲和指向不存在的端点 ID 时忽略亲和
	missing := newTestResolverWithAffinity(t, &fakeAffinity{byKey: map[string]service.AffinityRecord{"gpt-4|k1": {EndpointID: 99999, Worth: 2048}}}, cands...)
	got, outcome, err = missing.ResolveCandidatesWithAffinity(context.Background(), 1, "gpt-4", service.AffinityHint{Key: "k1"}, nil)
	if err != nil || len(got) != 2 || outcome != enum.AffinityOutcomeMiss {
		t.Fatalf("missing pin: len=%d outcome=%s err=%v", len(got), outcome, err)
	}
}

// TestAffinityColdAndWithinTurn 缓存价值不足时跨轮不粘（cold），但工具回合内仍粘住。
func TestAffinityColdAndWithinTurn(t *testing.T) {
	t.Parallel()
	cands := []cand{
		{alias: "gpt-4", endpoint: "ep-a", priority: 0, weight: 1},
		{alias: "gpt-4", endpoint: "ep-b", priority: 0, weight: 1},
	}
	ids := idsByName(t, newTestResolver(t, cands...))
	aff := &fakeAffinity{byKey: map[string]service.AffinityRecord{"gpt-4|k1": {EndpointID: ids["ep-b"], Worth: 100}}}
	r := newTestResolverWithAffinity(t, aff, cands...)

	_, outcome, err := r.ResolveCandidatesWithAffinity(context.Background(), 1, "gpt-4", service.AffinityHint{Key: "k1"}, nil)
	if err != nil || outcome != enum.AffinityOutcomeCold {
		t.Fatalf("outcome = %s err = %v, want cold", outcome, err)
	}
	for range 20 {
		got, outcome, err := r.ResolveCandidatesWithAffinity(context.Background(), 1, "gpt-4", service.AffinityHint{Key: "k1", WithinTurn: true}, nil)
		if err != nil || outcome != enum.AffinityOutcomeStick || got[0].Endpoint.Name() != "ep-b" {
			t.Fatalf("within turn: first = %s outcome = %s err = %v, want ep-b stick", got[0].Endpoint.Name(), outcome, err)
		}
	}
}

// newOAuthResolver 两个同档订阅端点（oauth-a id=1、oauth-b id=2），额度与沉底按参数设置。
func newOAuthResolver(t *testing.T, aff service.EndpointAffinity, sink service.EndpointSink, quotas map[uint]vo.QuotaSnapshot) service.EndpointResolver {
	t.Helper()
	epRepo := &multiEndpointRepo{byID: map[uint]*aggregate.Endpoint{}}
	modelRepo := &multiModelRepo{byAlias: map[string][]*aggregate.Model{}}
	for i, name := range []string{"oauth-a", "oauth-b"} {
		id := uint(i + 1)
		ep, err := aggregate.CreateEndpoint(id, name, "", "https://api.anthropic.com/v1", "", false, false, true, false, enum.EndpointAuthOAuthAnthropic)
		if err != nil {
			t.Fatalf("CreateEndpoint: %v", err)
		}
		ep.SetOAuthStatus(enum.OAuthCredentialStatusActive)
		ep.SetOAuthQuota(quotas[id])
		epRepo.byID[id] = ep
		m, err := aggregate.CreateModel(id, "claude", "claude-opus-4", id, true, 200000, 64000, []enum.InputModality{enum.InputModalityText})
		if err != nil {
			t.Fatalf("CreateModel: %v", err)
		}
		modelRepo.byAlias["claude"] = append(modelRepo.byAlias["claude"], m)
	}
	return service.NewEndpointResolver(epRepo, modelRepo, false, aff, service.SchedulingSignals{Sink: sink})
}

// TestAffinityYieldsSpentAndSunk 亲和端点已用尽或已沉底时，即使在工具回合内也让出、不置顶。
func TestAffinityYieldsSpentAndSunk(t *testing.T) {
	t.Parallel()
	now := time.Now()
	aff := &fakeAffinity{byKey: map[string]service.AffinityRecord{"claude|k1": {EndpointID: 1, Worth: 4096}}}
	hint := service.AffinityHint{Key: "k1", WithinTurn: true}

	spent := map[uint]vo.QuotaSnapshot{1: {Windows: []vo.QuotaWindow{{Key: "five_hour", UsedPercent: 99, ResetsAt: now.Add(time.Hour), WindowMinutes: 300}}}}
	got, outcome, err := newOAuthResolver(t, aff, nil, spent).ResolveCandidatesWithAffinity(context.Background(), 1, "claude", hint, nil)
	if err != nil || outcome != enum.AffinityOutcomeYieldSpent || got[0].Endpoint.AggregateID() != 2 {
		t.Fatalf("spent: first = %d outcome = %s err = %v, want 2 yield_spent", got[0].Endpoint.AggregateID(), outcome, err)
	}

	sink := &fakeSink{sunk: map[uint]time.Time{1: now}}
	got, outcome, err = newOAuthResolver(t, aff, sink, nil).ResolveCandidatesWithAffinity(context.Background(), 1, "claude", hint, nil)
	if err != nil || outcome != enum.AffinityOutcomeYieldSunk || got[0].Endpoint.AggregateID() != 2 {
		t.Fatalf("sunk: first = %d outcome = %s err = %v, want 2 yield_sunk", got[0].Endpoint.AggregateID(), outcome, err)
	}

	got, outcome, err = newOAuthResolver(t, aff, nil, nil).ResolveCandidatesWithAffinity(context.Background(), 1, "claude", hint, nil)
	if err != nil || outcome != enum.AffinityOutcomeStick || got[0].Endpoint.AggregateID() != 1 {
		t.Fatalf("healthy: first = %d outcome = %s err = %v, want 1 stick", got[0].Endpoint.AggregateID(), outcome, err)
	}
}
