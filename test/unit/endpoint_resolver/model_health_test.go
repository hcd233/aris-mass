package endpoint_resolver

import (
	"context"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

type fakeModelHealth struct {
	unavailable map[uint]string
}

func (f *fakeModelHealth) Unavailable(_ context.Context, endpointID uint, upstreamModel string) bool {
	return f.unavailable[endpointID] == upstreamModel
}

func (f *fakeModelHealth) Mark(context.Context, uint, string)  {}
func (f *fakeModelHealth) Clear(context.Context, uint, string) {}
func (f *fakeModelHealth) List(context.Context, int) ([]service.ModelHealthEntry, error) {
	return nil, nil
}

func TestEndpointResolver_UnavailableEvidenceOrdersLast(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alias := vo.EndpointAlias("shared-alias")

	ep1, _ := aggregate.CreateEndpoint(1, "primary", "https://one.example.com", "", "sk-1", true, false, false, false, enum.EndpointAuthAPIKey)
	ep2, _ := aggregate.CreateEndpoint(2, "backup", "https://two.example.com", "", "sk-2", true, false, false, false, enum.EndpointAuthAPIKey)
	m1, _ := aggregate.CreateModel(1, alias, "upstream-1", 1, true, 128000, 64000, []enum.InputModality{enum.InputModalityText})
	m2, _ := aggregate.CreateModel(2, alias, "upstream-2", 2, true, 128000, 64000, []enum.InputModality{enum.InputModalityText})
	_ = m1.SetScheduling(1, 1)
	_ = m2.SetScheduling(2, 1)

	resolver := service.NewEndpointResolver(
		&endpointByIDRepo{endpoints: map[uint]*aggregate.Endpoint{1: ep1, 2: ep2}},
		&staticModelRepo{models: []*aggregate.Model{m1, m2}},
		false,
		nil,
		service.SchedulingSignals{Health: &fakeModelHealth{unavailable: map[uint]string{1: "upstream-1"}}},
	)

	cands, err := resolver.ResolveCandidates(ctx, 0, alias, func(*aggregate.Endpoint) bool { return true })
	if err != nil {
		t.Fatalf("ResolveCandidates error: %v", err)
	}
	if len(cands) != 2 || cands[0].Endpoint.AggregateID() != 2 {
		t.Fatalf("candidates = %+v, want backup endpoint first", cands)
	}
}

func TestEndpointResolver_AllUnavailableKeepsOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	alias := vo.EndpointAlias("shared-alias")

	ep1, _ := aggregate.CreateEndpoint(1, "primary", "https://one.example.com", "", "sk-1", true, false, false, false, enum.EndpointAuthAPIKey)
	ep2, _ := aggregate.CreateEndpoint(2, "backup", "https://two.example.com", "", "sk-2", true, false, false, false, enum.EndpointAuthAPIKey)
	m1, _ := aggregate.CreateModel(1, alias, "upstream-1", 1, true, 128000, 64000, []enum.InputModality{enum.InputModalityText})
	m2, _ := aggregate.CreateModel(2, alias, "upstream-2", 2, true, 128000, 64000, []enum.InputModality{enum.InputModalityText})
	_ = m1.SetScheduling(1, 1)
	_ = m2.SetScheduling(2, 1)

	resolver := service.NewEndpointResolver(
		&endpointByIDRepo{endpoints: map[uint]*aggregate.Endpoint{1: ep1, 2: ep2}},
		&staticModelRepo{models: []*aggregate.Model{m1, m2}},
		false,
		nil,
		service.SchedulingSignals{Health: &fakeModelHealth{unavailable: map[uint]string{1: "upstream-1", 2: "upstream-2"}}},
	)

	cands, err := resolver.ResolveCandidates(ctx, 0, alias, func(*aggregate.Endpoint) bool { return true })
	if err != nil {
		t.Fatalf("ResolveCandidates error: %v", err)
	}
	if len(cands) != 2 || cands[0].Endpoint.AggregateID() != 1 {
		t.Fatalf("candidates = %+v, want original order when all unavailable", cands)
	}
}
