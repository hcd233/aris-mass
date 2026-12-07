package google_native_test

import (
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/util"
	"net/http"
	"testing"
)

func TestGoogleCredentialsNotInHeadersOrBaseURL(t *testing.T) {
	t.Parallel()
	h := http.Header{"X-Goog-Api-Key": {"secret"}}
	if util.MaskHTTPHeadersForLog(h)["X-Goog-Api-Key"] == "secret" {
		t.Error("Google credential is not masked")
	}
	for _, s := range []string{"https://example.com/v1beta?key=secret", "https://example.com/v1beta#fragment"} {
		_, err := aggregate.CreateEndpoint(0, "g", "", "", "k", false, false, false, false, enum.EndpointAuthAPIKey, aggregate.GoogleConfig{BaseURL: s, Enabled: true})
		if err == nil {
			t.Error("base URL must be a path, not query or fragment")
		}
	}
}
