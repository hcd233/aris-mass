package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	clientapi "github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/ui"
)

func TestRequestTraceID(t *testing.T) {
	t.Parallel()
	const id = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name    string
		headers []string
		want    bool
	}{
		{name: "canonical", headers: []string{id}, want: true},
		{name: "missing"},
		{name: "multiple", headers: []string{id, id}},
		{name: "joined", headers: []string{id + "," + id}},
		{name: "uppercase", headers: []string{"ABCD" + id[4:]}},
		{name: "wrong version", headers: []string{strings.Replace(id, "4111", "5111", 1)}},
		{name: "wrong variant", headers: []string{strings.Replace(id, "8111", "1111", 1)}},
		{name: "deceptive", headers: []string{"private-" + id}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for _, header := range tc.headers {
					w.Header().Add("X-Trace-Id", header)
				}
				http.Error(w, "private-body", http.StatusForbidden)
			}))
			t.Cleanup(srv.Close)
			err := clientapi.New(srv.URL, "test", nil).CheckAPIKey(t.Context())
			text := ui.ErrorMessage(err)
			if err == nil || strings.Contains(text, "traceID="+id) != tc.want || strings.Contains(text, "private") {
				t.Error("terminal output did not isolate the validated response id")
			}
			if strings.Contains(clientapi.Diagnostic(err), id) {
				t.Error("stable diagnostic must not include per-request data")
			}
		})
	}
}

func TestModelListTrace(t *testing.T) {
	t.Parallel()
	const id = "22222222-2222-4222-9222-222222222222"
	for _, data := range []string{`{"error":{"code":10002,"message":"private-rejection"}}`, `private-invalid-json`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Trace-Id", id)
			_, _ = w.Write([]byte(data))
		}))
		t.Cleanup(server.Close)
		_, err := clientapi.New(server.URL, "test", nil).ListModels(t.Context())
		text := ui.ErrorMessage(err)
		if err == nil || !strings.Contains(text, "traceID="+id) || strings.Contains(text, "private") {
			t.Error("model list failure must include id without body")
		}
	}
}
