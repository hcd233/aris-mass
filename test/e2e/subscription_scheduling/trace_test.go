package subscription_scheduling

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/dto"
)

func TestAuditAffinityByResponseTrace(t *testing.T) {
	t.Parallel()
	const first = "trace-first"
	const tool = "trace-tool"
	cases := []struct {
		name, firstTrace, toolTrace, toolEndpoint string
		wantReady                                 bool
		wantError                                 string
	}{
		{name: "same endpoint", firstTrace: first, toolTrace: tool, toolEndpoint: "A", wantReady: true},
		{name: "different endpoints", firstTrace: first, toolTrace: tool, toolEndpoint: "B", wantError: "endpoint"},
		{name: "missing audit", firstTrace: first, toolTrace: "trace-pending"},
		{name: "missing response trace", firstTrace: first, wantError: "trace"},
		{name: "duplicate response trace", firstTrace: first, toolTrace: first, wantError: "trace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// 两条近期的其他流量与目标 trace 模糊匹配且同端点，但不是本次请求。
			logs := []*dto.AuditLogItem{
				{TraceID: first + "-other", Endpoint: "C", ModelID: "requested-alias", CreatedAt: time.Now()},
				{TraceID: tool + "-other", Endpoint: "C", ModelID: "requested-alias", CreatedAt: time.Now()},
				{TraceID: first + "-another", Endpoint: "C"},
				{TraceID: tool + "-another", Endpoint: "C"},
				{TraceID: first, Endpoint: "A", ModelID: "upstream-model"},
				{TraceID: tool, Endpoint: tc.toolEndpoint, ModelID: "upstream-model"},
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				page, _ := strconv.Atoi(q.Get("page"))
				pageSize, _ := strconv.Atoi(q.Get("pageSize"))
				if r.URL.Path != "/api/web/v1/audit/model/log/list" || page < 1 || pageSize < 1 {
					http.NotFound(w, r)
					return
				}
				matches := []*dto.AuditLogItem{}
				for _, log := range logs {
					if q.Has("filter") && q.Get("filter") != "model:"+log.ModelID {
						continue
					}
					if strings.Contains(log.TraceID, q.Get("query")) {
						matches = append(matches, log)
					}
				}
				// 按实际页大小切分；两个同前缀的其他请求先于目标。
				rsp := dto.ListAuditLogsRsp{PageInfo: &model.PageInfo{Page: page, PageSize: pageSize, Total: int64(len(matches))}}
				if start := (page - 1) * pageSize; start < len(matches) {
					rsp.Logs = matches[start:min(start+pageSize, len(matches))]
				}
				if err := sonic.ConfigDefault.NewEncoder(w).Encode(rsp); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(srv.Close)
			env := e2eEnv{baseURL: srv.URL, model: "requested-alias"}
			ready, err := auditAffinity(t, env, tc.firstTrace, tc.toolTrace)
			if ready != tc.wantReady || (err != nil) != (tc.wantError != "") {
				t.Fatalf("ready=%t err=%v; want ready=%t error containing %q", ready, err, tc.wantReady, tc.wantError)
			}
			if err != nil && !strings.Contains(err.Error(), tc.wantError) {
				t.Errorf("error = %v; want %q", err, tc.wantError)
			}
		})
	}
}

func TestSendMessageReturnsResponseTrace(t *testing.T) {
	t.Parallel()
	const trace = "response-trace"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(constant.HTTPHeaderTraceID, trace)
	}))
	t.Cleanup(srv.Close)
	if got := sendMessage(t, e2eEnv{baseURL: srv.URL}, "{}", "sample"); got != trace {
		t.Fatalf("trace = %q, want %q", got, trace)
	}
}
