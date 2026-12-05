package google_native_test

import (
	"context"
	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type resolver struct {
	service.EndpointResolver
	c service.Candidate
}

func (r resolver) ResolveCandidates(_ context.Context, uid uint, a vo.EndpointAlias, match func(*aggregate.Endpoint) bool) ([]service.Candidate, error) {
	if uid != 7 || a != "my-gemini" || !match(r.c.Endpoint) {
		return nil, ierr.ErrDataNotExists
	}
	return []service.Candidate{r.c}, nil
}

type recorder struct {
	usecase.TaskSubmitter
	tasks []*dto.ModelCallAuditTask
}

func (r *recorder) SubmitModelCallAuditTask(t *dto.ModelCallAuditTask) error {
	r.tasks = append(r.tasks, t)
	return nil
}

type tokenReport struct{ total int64 }

func (r *tokenReport) Report(_ context.Context, n int64) { r.total += n }
func TestRelayPreservesNativeBytesAndAccountsOnce(t *testing.T) {
	t.Parallel()
	const usage = `{"total_input_tokens":7,"total_cached_tokens":2,"total_output_tokens":23,"total_thought_tokens":49,"total_tokens":79}`
	for _, tc := range []struct {
		name, ct, body string
		failed         bool
	}{{"large-json", "application/json", `{"padding":"` + strings.Repeat("a", 17<<20) + `","status":"completed","usage":` + usage + "}", false}, {"json", "application/json", `{"status":"completed","usage":` + usage + "}", false}, {"sse", "text/event-stream", "data: {\"event_type\":\"interaction.completed\",\"interaction\":{\"status\":\"completed\",\"usage\":" + usage + "}}\n\n", false}, {"interrupt", "text/event-stream", ": still working\n\n", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var raw map[string]any
				b, _ := io.ReadAll(r.Body)
				if sonic.Unmarshal(b, &raw) != nil || raw["model"] != "real-model" || raw["extension"] != "keep" || r.Header.Get("x-goog-api-key") != "up-key" {
					t.Error("upstream contract broken")
				}
				w.Header().Set("Content-Type", tc.ct)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			ep, _ := aggregate.CreateEndpoint(1, "g", "", "", "up-key", false, false, false, false, enum.EndpointAuthAPIKey, aggregate.GoogleConfig{BaseURL: srv.URL, Enabled: true})
			m, err := aggregate.CreateModel(2, "my-gemini", "real-model", 1, true, 0, 0, []enum.InputModality{"text"})
			if err != nil {
				t.Fatal(err)
			}
			rec := new(recorder)
			u := usecase.NewGoogleNative(resolver{c: service.Candidate{Endpoint: ep, Model: m}}, newProxy(), nil, rec)
			ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, uint(7))
			report := new(tokenReport)
			ctx = context.WithValue(ctx, constant.CtxKeyTokenUsageReporter, report)
			relay, err := u.CreateInteraction(ctx, []byte(`{"model":"my-gemini","extension":"keep"}`))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(relay.Body)
			_ = relay.Body.Close()
			_ = relay.Body.Close()
			if string(b) != tc.body || len(rec.tasks) != 1 {
				t.Fatalf("bytes preserved=%v audits=%d", string(b) == tc.body, len(rec.tasks))
			}
			if !tc.failed && report.total != 79 {
				t.Errorf("rate limiter saw %d tokens, want 79", report.total)
			}
			a := rec.tasks[0]
			if tc.failed {
				if a.ErrorMessage == "" {
					t.Fatal("interrupted stream marked successful")
				}
			} else if a.InputTokens != 5 || a.CacheReadInputTokens != 2 || a.OutputTokens != 72 || a.ErrorMessage != "" {
				t.Fatalf("wrong accounting: %+v", a)
			}
			if strings.Contains(a.Endpoint, "up-key") {
				t.Fatal("credential in audit")
			}
		})
	}
}
