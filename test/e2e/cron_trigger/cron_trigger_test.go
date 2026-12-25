// Package cron_trigger 验证 cron 手动触发的全链路行为。
//
// 环境变量：
//   - BASE_URL   API 根地址（必填）
//   - JWT_TOKEN  管理员 JWT（必填）
package cron_trigger

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/test/e2e/e2eguard"
)

const e2eHTTPTimeout = 30 * time.Second

func mustE2EEnv(t *testing.T) (baseURL, jwtToken string) {
	t.Helper()
	baseURL = os.Getenv("BASE_URL")
	jwtToken = os.Getenv("JWT_TOKEN")
	if baseURL == "" || jwtToken == "" {
		t.Skip("BASE_URL and JWT_TOKEN are required for e2e test")
	}
	e2eguard.GuardLiveTarget(t, baseURL)
	return strings.TrimRight(baseURL, "/"), jwtToken
}

func doJSON[T any](t *testing.T, method, target, jwtToken string) *T {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	if err != nil {
		t.Fatalf("build request failed: %v", err)
	}
	req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+jwtToken)
	client := &http.Client{Timeout: e2eHTTPTimeout}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("send %s %s failed: %v", method, target, err)
	}
	defer resp.Body.Close()
	traceID := resp.Header.Get(constant.HTTPHeaderTraceID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s status=%d traceID=%s", target, resp.StatusCode, traceID)
	}
	var result *T
	if err := sonic.ConfigDefault.NewDecoder(resp.Body).Decode(&result); err != nil || result == nil {
		t.Fatalf("invalid %s response traceID=%s: %v", target, traceID, err)
	}
	return result
}

func TestE2E_CronManualTrigger_ProducesManualAudit(t *testing.T) {
	t.Parallel()
	baseURL, jwtToken := mustE2EEnv(t)
	jobs := doJSON[dto.ListCronJobsRsp](
		t,
		http.MethodGet,
		baseURL+"/api/web/v1/cron/list?page=1&pageSize=20",
		jwtToken,
	)
	if jobs.Error != nil {
		t.Fatalf("list cron jobs business error: %d", jobs.Error.Code)
	}
	if len(jobs.Jobs) == 0 || jobs.Jobs[0] == nil {
		t.Fatal("no cron jobs found")
	}
	name := jobs.Jobs[0].Name
	if name == "" {
		t.Fatal("missing cron job name")
	}
	// 任务使用独立 trace，触发响应不含审计 ID。以触发前的最大 ID 排除同秒旧记录。
	auditURL := baseURL + "/api/web/v1/audit/cron/log/list?page=1&pageSize=20&sort=desc&sortField=id&query=" + url.QueryEscape(name)
	listAudits := func() []*dto.CronCallAuditItem {
		audits := doJSON[dto.ListCronCallAuditsRsp](t, http.MethodGet, auditURL, jwtToken)
		if audits.Error != nil {
			t.Fatalf("list cron audits business error: %d", audits.Error.Code)
		}
		for _, log := range audits.Logs {
			if log == nil || log.ID == 0 {
				t.Fatal("missing cron audit id")
			}
		}
		return audits.Logs
	}
	var before uint
	for _, log := range listAudits() {
		before = max(before, log.ID)
	}
	trigger := doJSON[dto.TriggerCronJobRsp](
		t,
		http.MethodPost,
		baseURL+"/api/web/v1/cron/trigger?name="+url.QueryEscape(name),
		jwtToken,
	)
	if trigger.Error != nil {
		t.Fatalf("trigger cron job %q business error: %d", name, trigger.Error.Code)
	}

	deadline := time.Now().Add(e2eHTTPTimeout)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		for _, log := range listAudits() {
			if log.ID <= before || log.CronName != name {
				continue
			}
			if log.TriggerSource == "manual" && log.Status == "success" {
				t.Logf("found successful manual audit record: %s", log.CreatedAt)
				return
			}
		}
		<-ticker.C
	}
	t.Fatalf("successful manual trigger audit for %q not found within timeout", name)
}

func TestE2E_CronTrigger_NotFound(t *testing.T) {
	t.Parallel()
	baseURL, jwtToken := mustE2EEnv(t)
	rsp := doJSON[dto.TriggerCronJobRsp](
		t,
		http.MethodPost,
		baseURL+"/api/web/v1/cron/trigger?name=non-existent-job",
		jwtToken,
	)
	if rsp.Error == nil || rsp.Error.Code != 10003 {
		t.Fatal("expected error code 10003 for unknown cron job")
	}
}
