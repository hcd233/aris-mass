package chat_to_response

import (
	"io"
	"net/http"
	"strings"
	"testing"

	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
)

func TestNativeChatStreamTermination(t *testing.T) {
	t.Parallel()
	const (
		delta = `data: {"choices":[{"index":0,"delta":{"content":"start"}}]}` + "\n\n"
		stop  = `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`
		usage = `data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
		done  = "data: [DONE]"
	)
	for _, tc := range []struct {
		name, body                              string
		success, metered, multiple, failedUsage bool
	}{
		{name: "empty"},
		{name: "error and usage", body: delta + `data: {"error":{"message":"bad"},"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}` + "\n\n" + done + "\n\n", failedUsage: true},
		{name: "error finish and usage", body: delta + `data: {"choices":[{"index":0,"delta":{},"finish_reason":"error"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}` + "\n\n" + done + "\n\n", failedUsage: true},
		{name: "error finish", body: delta + `data: {"choices":[{"index":0,"delta":{},"finish_reason":"error"}]}` + "\n\n" + done + "\n\n"},
		{name: "missing index zero", body: `data: {"choices":[{"index":1,"delta":{"content":"hi"},"finish_reason":"stop"}]}` + "\n\n"},
		{name: "event error", body: delta + "event: error\n\n" + done + "\n\n"},
		{name: "partial no usage", body: delta},
		{name: "empty done", body: done + "\n\n"},
		{name: "truncated", body: delta + usage + "\n\n", metered: true},
		{name: "missing choice", body: delta + stop + "\n\n", multiple: true},
		{name: "explicit error", body: delta + `data: {"error":{"message":"bad"}}` + "\n\n" + done + "\n\n"},
		{name: "invalid chunk", body: delta + "data: {\n\n" + done + "\n\n"},
		{name: "finish at eof", body: delta + stop, success: true},
		{name: "late usage", body: delta + stop + "\n\n" + usage, success: true, metered: true},
		{name: "done at eof", body: delta + done, success: true},
		{name: "done before extra data", body: delta + done + "\n\n" + delta, success: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, true, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.body)
			})
			prices := dbmodel.Model{
				PricingCurrency: "USD",
				PricingRules:    []dbmodel.ModelPricingRule{{InputPriceMicro: 1_000_000, OutputPriceMicro: 2_000_000}},
			}
			if err := f.db.Model(&dbmodel.Model{}).Where("alias = ?", "c2r-alias").Updates(prices).Error; err != nil {
				t.Fatal(err)
			}
			request := "tools_stream"
			if tc.multiple {
				request = "native_multiple"
			}
			resp := f.postChat(t, request)
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			body := string(data)
			if strings.Count(body, done) != boolCount(tc.success) || strings.Contains(body, `"error":`) == tc.success || strings.Count(body, "start") > 1 {
				t.Errorf("terminal frame mismatch: %s", body)
			}
			if tc.name == "truncated" && !strings.Contains(body, "incomplete") {
				t.Errorf("missing incomplete error: %s", body)
			}
			if tc.metered && !strings.Contains(body, `"total_tokens":15`) {
				t.Error("missing usage frame")
			}
			f.capture.mu.Lock()
			calls := f.capture.called
			f.capture.mu.Unlock()
			if calls != 1 {
				t.Errorf("upstream calls=%d", calls)
			}
			s := f.submitter
			s.mu.Lock()
			defer s.mu.Unlock()
			if len(s.auditTasks) != 1 || len(s.storeTasks) != boolCount(tc.success) {
				t.Fatalf("audits=%d stores=%d", len(s.auditTasks), len(s.storeTasks))
			}
			a := s.auditTasks[0]
			if (a.UpstreamStatusCode == http.StatusOK) != tc.success || (a.ErrorMessage == "") != tc.success {
				t.Errorf("status=%d error=%q", a.UpstreamStatusCode, a.ErrorMessage)
			}
			if (tc.metered || tc.failedUsage) && (a.InputTokens != 10 || a.OutputTokens != 5 || a.CostMicro == nil || *a.CostMicro != 20) {
				t.Errorf("usage lost: %+v", a)
			}
		})
	}
}

func boolCount(ok bool) int {
	if ok {
		return 1
	}
	return 0
}
