package chat_to_response

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"

	auditquery "github.com/hcd233/aris-mass/internal/application/audit/query"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/handler"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
)

func TestResponsesCachePricingAndRoutingAudit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		stream bool
	}{
		{name: "JSON"},
		{name: "SSE", stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			f := newFixture(t, false, func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				http.Error(w, "internal-provider-diagnostic", http.StatusServiceUnavailable)
			})
			upstreamBody, err := os.ReadFile("fixtures/cache_usage.json")
			if err != nil {
				t.Fatal(err)
			}
			success := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n",
						bytes.TrimSpace(upstreamBody))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(upstreamBody)
			}))
			t.Cleanup(success.Close)
			addPricedFallback(t, f, success.URL)

			alias := "c2r-alias"
			body, err := sonic.Marshal(dto.OpenAICreateResponseReq{
				Model: &alias, Input: &dto.ResponseInput{Text: "hello"}, Stream: &tc.stream,
			})
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.baseURL+"/api/openai/v1/responses", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+testAPIKey)
			req.Header.Set("Content-Type", "application/json")
			resp, err := f.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			out, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != http.StatusOK || !bytes.Contains(out, []byte("resp_cache")) {
				t.Fatalf("status=%d response=%s err=%v", resp.StatusCode, out, err)
			}
			if requests.Load() != 2 {
				t.Fatalf("primary requests = %d, want initial plus one retry", requests.Load())
			}

			assertCacheAndRoutingAudit(t, f)
		})
	}
}

func addPricedFallback(t *testing.T, f *fixture, url string) {
	t.Helper()
	ep := &dbmodel.Endpoint{
		UserID: f.userID, Name: "ep-fallback", OpenaiBaseURL: url, APIKey: "sk-upstream",
		SupportOpenAIResponse: true,
	}
	if err := f.db.Create(ep).Error; err != nil {
		t.Fatal(err)
	}
	m := &dbmodel.Model{
		UserID: f.userID, Alias: "c2r-alias", ModelID: "c2r-alias", UpstreamModel: "gpt-up",
		EndpointID: ep.ID, Priority: 1, Capabilities: []enum.InputModality{enum.InputModalityText},
		PricingCurrency: "USD",
		PricingRules: []dbmodel.ModelPricingRule{
			{
				InputPriceMicro: 10_000_000, CacheReadPriceMicro: 1_000_000,
				CacheCreation30mPriceMicro: lo.ToPtr(int64(12_500_000)),
				CacheCreation12hPriceMicro: lo.ToPtr(int64(25_000_000)),
			},
		},
	}
	if err := f.db.Create(m).Error; err != nil {
		t.Fatal(err)
	}
}

//nolint:gocognit // 顺序断言终局审计的全部字段
func assertCacheAndRoutingAudit(t *testing.T, f *fixture) {
	t.Helper()
	tasks := func() []*dto.ModelCallAuditTask {
		f.submitter.mu.Lock()
		defer f.submitter.mu.Unlock()
		return append([]*dto.ModelCallAuditTask{}, f.submitter.auditTasks...)
	}()
	if len(tasks) != 1 {
		t.Fatalf("audit tasks = %d, want one terminal record", len(tasks))
	}
	if err := f.db.AutoMigrate(&dbmodel.ModelCallAudit{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewAuditRepository(f.db, nil)
	writer := pool.NewPoolManager(f.db, repo, nil, nil, nil)
	err := writer.SubmitModelCallAuditTask(tasks[0])
	writer.Stop()
	if err != nil {
		t.Fatal(err)
	}
	service := auditquery.NewAuditService(
		auditquery.NewListAllAuditLogsHandler(repo),
		auditquery.NewListAuditLogsByUserHandler(repo, repository.NewAPIKeyRepository(f.db)),
		nil,
	)
	h := handler.NewAuditHandler(handler.AuditDependencies{Service: service})
	ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, f.userID)
	response, err := h.HandleListAuditLogs(
		context.WithValue(ctx, constant.CtxKeyPermission, enum.PermissionUser),
		&dto.ListAuditLogsReq{Page: 1, PageSize: 10},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Body.Logs) != 1 {
		t.Fatalf("audit logs = %d, want 1", len(response.Body.Logs))
	}
	log := response.Body.Logs[0]
	if log.Endpoint != "ep-fallback" || log.IsError || log.UpstreamStatusCode != http.StatusOK {
		t.Fatalf("unexpected terminal outcome: %+v", log)
	}
	if log.InputTokens != 1_000 || log.CacheCreationInputTokens != 7_000 || log.Cost == nil || *log.Cost != 0.1515 {
		t.Fatalf("unexpected audit tokens or cost: %+v", log)
	}
	if log.CacheCostStatus != enum.CacheCostStatusComparable {
		t.Fatalf("cache cost status = %q, want comparable", log.CacheCostStatus)
	}
	if log.UncachedInputCost == nil || *log.UncachedInputCost != 0.12 {
		t.Fatalf("uncached baseline = %v, want 0.12", log.UncachedInputCost)
	}
	if log.CacheWriteLongCost == nil || *log.CacheWriteLongCost != 0.1 {
		t.Fatalf("long write cost = %v, want 0.1", log.CacheWriteLongCost)
	}

	wire, err := sonic.Marshal(log)
	if err != nil {
		t.Fatal(err)
	}
	var details struct {
		CacheCreation12hInputTokens int `json:"cacheCreation12hInputTokens"`
		Routing                     struct {
			Events []struct {
				Endpoint        string `json:"endpoint"`
				EndpointSeq     int    `json:"endpointSeq"`
				Action          string `json:"action"`
				Reason          string `json:"reason"`
				StatusCode      int    `json:"statusCode"`
				NextEndpoint    string `json:"nextEndpoint"`
				NextEndpointSeq int    `json:"nextEndpointSeq"`
			} `json:"events"`
		} `json:"routing"`
	}
	if err := sonic.Unmarshal(wire, &details); err != nil {
		t.Fatal(err)
	}
	if len(details.Routing.Events) != 2 {
		t.Fatalf("want retry and fallback on this audit record, got %s", wire)
	}
	for _, event := range details.Routing.Events {
		if event.Endpoint != "" || event.StatusCode != http.StatusServiceUnavailable || event.Reason != "http_error" {
			t.Errorf("unexpected route event: %+v", event)
		}
	}
	retry, fallback := details.Routing.Events[0], details.Routing.Events[1]
	if retry.Action != "retry" || retry.EndpointSeq != 1 {
		t.Fatalf("unexpected retry event: %+v", retry)
	}
	if fallback.Action != "fallback" || fallback.NextEndpoint != "" || fallback.NextEndpointSeq != 2 {
		t.Fatalf("unexpected routing order: %+v", details.Routing.Events)
	}
	if bytes.Contains(wire, []byte("internal-provider-diagnostic")) {
		t.Fatal("routing audit leaked an upstream response body")
	}
	if details.CacheCreation12hInputTokens != 4_000 {
		t.Errorf("12h writes = %d, want 4000", details.CacheCreation12hInputTokens)
	}
	demo, err := h.HandleListAuditLogs(
		context.WithValue(ctx, constant.CtxKeyPermission, enum.PermissionDemo),
		&dto.ListAuditLogsReq{Page: 1, PageSize: 10},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(demo.Body.Logs) != 1 || demo.Body.Logs[0].Routing != nil {
		t.Fatal("demo audit must keep the record and hide the route history")
	}
}

// TestRoutingAuditViewerBoundaries 验证候选端点按请求内序号稳定标识，并按管理员/本人/Demo/他人裁剪。
func TestRoutingAuditViewerBoundaries(t *testing.T) {
	t.Parallel()
	var failingCalls atomic.Int32
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		failingCalls.Add(1)
		http.Error(w, "internal-provider-diagnostic", http.StatusServiceUnavailable)
	}))
	t.Cleanup(failing.Close)
	upstreamBody, err := os.ReadFile("fixtures/cache_usage.json")
	if err != nil {
		t.Fatal(err)
	}
	success := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(upstreamBody)
	}))
	t.Cleanup(success.Close)

	f := newFixture(t, false, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unused", http.StatusServiceUnavailable)
	})
	first := &dbmodel.Endpoint{
		UserID: f.userID, Name: "ep-first", OpenaiBaseURL: failing.URL, APIKey: "sk-1", SupportOpenAIResponse: true,
	}
	second := &dbmodel.Endpoint{
		UserID: f.userID, Name: "ep-second", OpenaiBaseURL: success.URL, APIKey: "sk-2", SupportOpenAIResponse: true,
	}
	if err := f.db.Create(first).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(second).Error; err != nil {
		t.Fatal(err)
	}
	for priority, endpointID := range []uint{first.ID, second.ID} {
		m := &dbmodel.Model{
			UserID: f.userID, Alias: "boundary-alias", ModelID: "boundary-alias", UpstreamModel: "gpt-up",
			EndpointID: endpointID, Priority: priority,
			Capabilities: []enum.InputModality{enum.InputModalityText},
		}
		if err := f.db.Create(m).Error; err != nil {
			t.Fatal(err)
		}
	}

	alias := "boundary-alias"
	body, err := sonic.Marshal(dto.OpenAICreateResponseReq{Model: &alias, Input: &dto.ResponseInput{Text: "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.baseURL+"/api/openai/v1/responses", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if failingCalls.Load() != 2 {
		t.Fatalf("failing endpoint calls = %d, want initial plus one retry", failingCalls.Load())
	}

	f.submitter.mu.Lock()
	tasks := append([]*dto.ModelCallAuditTask{}, f.submitter.auditTasks...)
	f.submitter.mu.Unlock()
	if len(tasks) != 1 {
		t.Fatalf("audit tasks = %d, want 1", len(tasks))
	}
	if err := f.db.AutoMigrate(&dbmodel.ModelCallAudit{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewAuditRepository(f.db, nil)
	writer := pool.NewPoolManager(f.db, repo, nil, nil, nil)
	if err := writer.SubmitModelCallAuditTask(tasks[0]); err != nil {
		t.Fatal(err)
	}
	writer.Stop()
	h := handler.NewAuditHandler(handler.AuditDependencies{Service: auditquery.NewAuditService(
		auditquery.NewListAllAuditLogsHandler(repo),
		auditquery.NewListAuditLogsByUserHandler(repo, repository.NewAPIKeyRepository(f.db)),
		nil,
	)})
	ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, f.userID)

	list := func(permission enum.Permission, userID uint) []*dto.AuditLogItem {
		t.Helper()
		reqCtx := context.WithValue(context.WithValue(ctx, constant.CtxKeyPermission, permission), constant.CtxKeyUserID, userID)
		rsp, err := h.HandleListAuditLogs(reqCtx, &dto.ListAuditLogsReq{Page: 1, PageSize: 10})
		if err != nil {
			t.Fatal(err)
		}
		return rsp.Body.Logs
	}

	adminLogs := list(enum.PermissionAdmin, f.userID)
	if len(adminLogs) != 1 || adminLogs[0].Routing == nil || len(adminLogs[0].Routing.Events) != 2 {
		t.Fatalf("admin logs = %+v", adminLogs)
	}
	adminEvents := adminLogs[0].Routing.Events
	if adminEvents[0].Endpoint != "ep-first" || adminEvents[0].EndpointSeq != 1 ||
		adminEvents[1].NextEndpoint != "ep-second" || adminEvents[1].NextEndpointSeq != 2 {
		t.Fatalf("候选端点应按稳定序号标识: %+v", adminEvents)
	}

	userLogs := list(enum.PermissionUser, f.userID)
	if len(userLogs) != 1 || userLogs[0].Routing == nil {
		t.Fatalf("user logs = %+v", userLogs)
	}
	for _, event := range userLogs[0].Routing.Events {
		if event.Endpoint != "" || event.NextEndpoint != "" {
			t.Fatalf("普通用户不应看到端点名: %+v", event)
		}
	}
	if userLogs[0].Routing.Events[1].NextEndpointSeq != 2 {
		t.Fatalf("普通用户仍应看到序号: %+v", userLogs[0].Routing.Events)
	}

	demoLogs := list(enum.PermissionDemo, f.userID)
	if len(demoLogs) != 1 || demoLogs[0].Routing != nil {
		t.Fatalf("demo must hide routing: %+v", demoLogs)
	}

	other := &dbmodel.User{Name: "other-user", GithubBindID: "gh-other", GoogleBindID: "gg-other", Permission: enum.PermissionUser}
	if err := f.db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	if logs := list(enum.PermissionUser, other.ID); len(logs) != 0 {
		t.Fatalf("other user must not see records, got %d", len(logs))
	}
}
