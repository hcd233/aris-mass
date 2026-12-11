package cron_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/cron"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
)

type probeFakeHealth struct {
	entries []service.ModelHealthEntry
	cleared []service.ModelHealthEntry
	marked  []service.ModelHealthEntry
}

func (f *probeFakeHealth) Unavailable(context.Context, uint, string) bool { return false }

func (f *probeFakeHealth) Mark(_ context.Context, endpointID uint, upstreamModel string) {
	f.marked = append(f.marked, service.ModelHealthEntry{EndpointID: endpointID, UpstreamModel: upstreamModel})
}

func (f *probeFakeHealth) Clear(_ context.Context, endpointID uint, upstreamModel string) {
	f.cleared = append(f.cleared, service.ModelHealthEntry{EndpointID: endpointID, UpstreamModel: upstreamModel})
}

func (f *probeFakeHealth) List(context.Context, int) ([]service.ModelHealthEntry, error) {
	return f.entries, nil
}

type probeFakeEndpointRepo struct {
	byID map[uint]*aggregate.Endpoint
}

func (r *probeFakeEndpointRepo) FindByID(_ context.Context, id uint, _ *uint) (*aggregate.Endpoint, error) {
	return r.byID[id], nil
}

func TestSweepModelHealthProbeClearAndRefresh(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Model string `json:"model"`
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || sonic.Unmarshal(raw, &body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch body.Model {
		case "missing-model":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"model_not_found","message":"model missing-model not found"}}`))
		default:
			_, _ = w.Write([]byte(`{"id":"probe","choices":[]}`))
		}
	}))
	defer server.Close()

	ep, _ := aggregate.CreateEndpoint(1, "probe", server.URL, "", "sk-test", true, false, false, false, enum.EndpointAuthAPIKey)
	health := &probeFakeHealth{entries: []service.ModelHealthEntry{
		{EndpointID: 1, UpstreamModel: "ok-model"},
		{EndpointID: 1, UpstreamModel: "missing-model"},
	}}
	repo := &probeFakeEndpointRepo{byID: map[uint]*aggregate.Endpoint{1: ep}}

	stats, err := cron.SweepModelHealthProbe(context.Background(), health, repo, server.Client())
	if err != nil {
		t.Fatalf("SweepModelHealthProbe error: %v", err)
	}
	if stats.Probed != 2 || stats.Cleared != 1 || stats.Refreshed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if len(health.cleared) != 1 || health.cleared[0].UpstreamModel != "ok-model" {
		t.Fatalf("cleared = %+v", health.cleared)
	}
	if len(health.marked) != 1 || health.marked[0].UpstreamModel != "missing-model" {
		t.Fatalf("marked = %+v", health.marked)
	}
}

func TestSweepModelHealthProbeSkipsOAuth(t *testing.T) {
	t.Parallel()

	ep, _ := aggregate.CreateEndpoint(1, "oauth", "https://example.com", "", "sk-test", true, false, false, false, enum.EndpointAuthOAuthOpenAI)
	health := &probeFakeHealth{entries: []service.ModelHealthEntry{{EndpointID: 1, UpstreamModel: "m"}}}
	stats, err := cron.SweepModelHealthProbe(context.Background(), health, &probeFakeEndpointRepo{byID: map[uint]*aggregate.Endpoint{1: ep}}, http.DefaultClient)
	if err != nil {
		t.Fatalf("SweepModelHealthProbe error: %v", err)
	}
	if stats.Probed != 0 || stats.Skipped != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}
