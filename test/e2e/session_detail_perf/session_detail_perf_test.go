// Package session_detail_perf 验证 Session 详情接口性能优化的端到端行为：
//   - GET /api/web/v1/session/metadata：返回 messageCount/toolCount，不含 IDs 数组
//   - GET /api/web/v1/session/message/list：page+pageSize 分页，返回 PageInfo
//   - GET /api/web/v1/session/tool/list：同上
//
// 环境变量：
//   - BASE_URL    API 根地址（必填）
//   - JWT_TOKEN   登录后的 JWT，含 user_id（必填）
//   - SESSION_ID  当前 JWT 所属用户拥有的会话 ID（必填，正整数）
package session_detail_perf

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/test/e2e/e2eguard"
)

const httpTimeout = 30 * time.Second

type sessionClient struct {
	baseURL string
	jwt     string
	id      uint64
}

func mustEnv(t *testing.T) sessionClient {
	t.Helper()
	baseURL, jwt, sessionID := os.Getenv("BASE_URL"), os.Getenv("JWT_TOKEN"), os.Getenv("SESSION_ID")
	if baseURL == "" || jwt == "" || sessionID == "" {
		t.Skip("BASE_URL, JWT_TOKEN and SESSION_ID are required for e2e test")
	}
	e2eguard.GuardLiveTarget(t, baseURL)
	id, err := strconv.ParseUint(sessionID, 10, 64)
	if err != nil || id == 0 {
		t.Fatal("SESSION_ID must be a positive integer")
	}
	return sessionClient{baseURL: strings.TrimRight(baseURL, "/"), jwt: jwt, id: id}
}

func (c sessionClient) get(t *testing.T, path, params string, out any) {
	t.Helper()
	url := fmt.Sprintf("%s/api/web/v1/session/%s?id=%d%s", c.baseURL, path, c.id, params)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.jwt)
	client := &http.Client{Timeout: httpTimeout}
	rsp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer rsp.Body.Close()
	if rsp.StatusCode != http.StatusOK {
		t.Fatalf("%s status = %d, want 200", path, rsp.StatusCode)
	}
	if err := sonic.ConfigDefault.NewDecoder(rsp.Body).Decode(out); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

type metadata struct {
	ID           uint64  `json:"id"`
	APIKeyName   *string `json:"apiKeyName"`
	MessageCount *int    `json:"messageCount"`
	ToolCount    *int    `json:"toolCount"`
	MessageIDs   []uint  `json:"messageIds"`
	ToolIDs      []uint  `json:"toolIds"`
}

func (c sessionClient) metadata(t *testing.T) *metadata {
	t.Helper()
	var rsp struct {
		Error   *struct{ Code int } `json:"error"`
		Session *metadata           `json:"session"`
	}
	c.get(t, "metadata", "", &rsp)
	if rsp.Error != nil {
		t.Fatalf("metadata business error: %d", rsp.Error.Code)
	}
	m := rsp.Session
	if m == nil || m.ID != c.id {
		t.Fatalf("metadata missing requested session %d", c.id)
	}
	if m.MessageCount == nil || *m.MessageCount < 0 {
		t.Fatal("missing or negative messageCount")
	}
	if m.ToolCount == nil || *m.ToolCount < 0 {
		t.Fatal("missing or negative toolCount")
	}
	if m.APIKeyName == nil {
		t.Fatal("missing apiKeyName")
	}
	if m.MessageIDs != nil || m.ToolIDs != nil {
		t.Fatal("metadata must not include message/tool ID arrays")
	}
	return m
}

type detailPage struct {
	Error    *struct{ Code int } `json:"error"`
	Messages []struct{}          `json:"messages"`
	Tools    []struct{}          `json:"tools"`
	PageInfo *struct {
		Page     int    `json:"page"`
		PageSize int    `json:"pageSize"`
		Total    *int64 `json:"total"`
	} `json:"pageInfo"`
}

func (p detailPage) checkFirstPage(t *testing.T, rows int) {
	t.Helper()
	if p.Error != nil {
		t.Fatalf("list business error: %d", p.Error.Code)
	}
	info := p.PageInfo
	if info == nil || info.Total == nil {
		t.Fatal("missing pageInfo or total")
	}
	if info.Page != 1 || info.PageSize != 10 {
		t.Fatalf("pageInfo.page=%d pageSize=%d, want 1/10", info.Page, info.PageSize)
	}
	if int64(rows) > *info.Total || rows > info.PageSize {
		t.Fatalf("invalid row count %d for total=%d", rows, *info.Total)
	}
}

func TestSessionDetailPerf_GetMetadata_Success(t *testing.T) {
	t.Parallel()
	mustEnv(t).metadata(t)
}

func TestSessionDetailPerf_ListMessages_Pagination(t *testing.T) {
	t.Parallel()
	var rsp detailPage
	mustEnv(t).get(t, "message/list", "&page=1&pageSize=10", &rsp)
	rsp.checkFirstPage(t, len(rsp.Messages))
}

func TestSessionDetailPerf_ListMessages_PageSizeRejected(t *testing.T) {
	t.Parallel()
	var rsp detailPage
	mustEnv(t).get(t, "message/list", "&page=1&pageSize=999", &rsp)
	if rsp.Error == nil || rsp.Error.Code != 10006 {
		t.Fatalf("pageSize=999: want validation error 10006, got %+v", rsp.Error)
	}
}

func TestSessionDetailPerf_ListTools_Pagination(t *testing.T) {
	t.Parallel()
	var rsp detailPage
	mustEnv(t).get(t, "tool/list", "&page=1&pageSize=10", &rsp)
	rsp.checkFirstPage(t, len(rsp.Tools))
}

func TestSessionDetailPerf_CacheConsistency(t *testing.T) {
	t.Parallel()
	client := mustEnv(t)
	first := client.metadata(t)
	second := client.metadata(t)
	if *first.MessageCount != *second.MessageCount {
		t.Errorf("messageCount inconsistent: first=%d second=%d", *first.MessageCount, *second.MessageCount)
	}
	if *first.ToolCount != *second.ToolCount {
		t.Errorf("toolCount inconsistent: first=%d second=%d", *first.ToolCount, *second.ToolCount)
	}
	if *first.APIKeyName != *second.APIKeyName {
		t.Error("apiKeyName inconsistent")
	}
}
