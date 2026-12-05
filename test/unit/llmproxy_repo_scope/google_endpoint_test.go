package llmproxy_repo_scope

import (
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"testing"
)

func TestGoogleOnlyEndpointRoundTripAndPatch(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	if err := db.AutoMigrate(&dbmodel.Endpoint{}); err != nil {
		t.Fatal(err)
	}
	const root = "https://example.com/v1beta"
	e, err := aggregate.CreateEndpoint(0, "Google", "", "", "fixture", false, false, false, false, enum.EndpointAuthAPIKey, aggregate.GoogleConfig{BaseURL: root, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	r := repository.NewEndpointRepository(db)
	owner := uint(7)
	id, err := r.Create(t.Context(), e, owner)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := r.FindByID(t.Context(), id, &owner)
	if err != nil || ep == nil || ep.GoogleBaseURL() != root || !ep.SupportGoogleInteraction() || ep.SupportOpenAIChatCompletion() {
		t.Fatalf("wrong persisted Google-only endpoint, err=%v", err)
	}
	other := uint(8)
	ep, err = r.FindByID(t.Context(), id, &other)
	if err == nil && ep != nil {
		t.Fatal("private endpoint visible to another owner")
	}
	url := "https://new.example.com/v1beta"
	err = r.Patch(t.Context(), id, &owner, false, func(ep *aggregate.Endpoint) error {
		return ep.UpdateGoogle(nil, nil, nil, nil, nil, nil, nil, nil, &url, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	ep, err = r.FindByID(t.Context(), id, &owner)
	if err != nil || ep.GoogleBaseURL() != url || !ep.SupportGoogleInteraction() {
		t.Fatalf("lost Google config on patch: %v", err)
	}
}
