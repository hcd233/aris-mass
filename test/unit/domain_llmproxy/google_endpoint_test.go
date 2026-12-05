package domain_llmproxy_test

import (
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"testing"
)

func TestGoogleOnlyEndpointCapability(t *testing.T) {
	t.Parallel()
	cfg := aggregate.GoogleConfig{BaseURL: "https://example.com/v1beta", Enabled: true}
	ep, err := aggregate.CreateEndpoint(0, "google", "", "", "key", false, false, false, false, enum.EndpointAuthAPIKey, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !ep.SupportGoogleInteraction() || ep.GoogleBaseURL() != cfg.BaseURL || ep.SupportAnthropicMessage() {
		t.Fatal("wrong capabilities")
	}
	no := ""
	if err := ep.UpdateGoogle(nil, nil, nil, nil, nil, nil, nil, nil, &no, nil); err == nil || ep.GoogleBaseURL() != cfg.BaseURL {
		t.Fatal("invalid update not rejected atomically")
	}
}
