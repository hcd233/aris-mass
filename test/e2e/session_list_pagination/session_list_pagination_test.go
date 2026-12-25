// Package session_list_pagination 验证 session/list 拆分 COUNT 后的分页语义：
// page 1 与 page 2 的 total 必须一致（旧窗口实现 page>1 空结果时会退化成 0），
// 且每页条数不超过 pageSize。
//
// 默认离线 skip，需显式提供 BASE_URL + WEB_TOKEN（admin JWT）。
package session_list_pagination

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/test/e2e/e2eguard"
)

const pageSize = 20

type listSessionsRsp struct {
	Error    *struct{ Code int } `json:"error"`
	Sessions []struct {
		ID uint `json:"id"`
	} `json:"sessions"`
	PageInfo *struct {
		Page     int    `json:"page"`
		PageSize int    `json:"pageSize"`
		Total    *int64 `json:"total"`
	} `json:"pageInfo"`
}

func (r listSessionsRsp) pageProblem(page int) string {
	if r.Error != nil {
		return fmt.Sprintf("business error %d", r.Error.Code)
	}
	info := r.PageInfo
	if info == nil || info.Total == nil {
		return "missing pageInfo or total"
	}
	if info.Page != page || info.PageSize != pageSize {
		return fmt.Sprintf("unexpected page=%d pageSize=%d", info.Page, info.PageSize)
	}
	total := *info.Total
	if total < 0 {
		return fmt.Sprintf("negative total: %d", total)
	}
	want := min(pageSize, max(0, total-int64(page-1)*pageSize))
	if got := int64(len(r.Sessions)); got != want {
		return fmt.Sprintf("got %d sessions, want %d for total=%d", got, want, total)
	}
	return ""
}

func mustWebEnv(t *testing.T) (baseURL, token string) {
	t.Helper()
	baseURL, token = os.Getenv("BASE_URL"), os.Getenv("WEB_TOKEN")
	if baseURL == "" || token == "" {
		t.Skip("BASE_URL and WEB_TOKEN are required for e2e test")
	}
	e2eguard.GuardLiveTarget(t, baseURL)
	return strings.TrimRight(baseURL, "/"), token
}

func fetchPage(t *testing.T, baseURL, token string, page int) int64 {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	url := baseURL + "/api/web/v1/session/list?page=" + strconv.Itoa(page) + "&pageSize=" + strconv.Itoa(pageSize)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session/list page %d status = %d, want 200", page, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read page %d body: %v", page, err)
	}
	var rsp listSessionsRsp
	if err := sonic.Unmarshal(body, &rsp); err != nil {
		t.Fatalf("decode page %d: %v", page, err)
	}
	if problem := rsp.pageProblem(page); problem != "" {
		t.Fatalf("session/list page %d: %s", page, problem)
	}
	return *rsp.PageInfo.Total
}

func TestSessionListPageContract(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		body  string
		valid bool
	}{
		{name: "expired token", body: `{"error":{"code":10001}}`},
		{name: "error with pagination", body: `{"error":{"code":10001},"pageInfo":{"page":2,"pageSize":20,"total":0}}`},
		{name: "missing page info", body: `{}`},
		{name: "missing total", body: `{"pageInfo":{"page":2,"pageSize":20}}`},
		{name: "wrong page", body: `{"pageInfo":{"page":1,"pageSize":20,"total":0}}`},
		{name: "wrong size", body: `{"pageInfo":{"page":2,"pageSize":10,"total":0}}`},
		{name: "negative total", body: `{"pageInfo":{"page":2,"pageSize":20,"total":-1}}`},
		{name: "missing rows", body: `{"pageInfo":{"page":2,"pageSize":20,"total":21}}`},
		{name: "empty dataset", body: `{"pageInfo":{"page":2,"pageSize":20,"total":0}}`, valid: true},
		{name: "empty second page", body: `{"pageInfo":{"page":2,"pageSize":20,"total":11}}`, valid: true},
		{name: "last row", body: `{"pageInfo":{"page":2,"pageSize":20,"total":21},"sessions":[{"id":7}]}`, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var rsp listSessionsRsp
			if err := sonic.UnmarshalString(tc.body, &rsp); err != nil {
				t.Fatal(err)
			}
			if problem := rsp.pageProblem(2); (problem == "") != tc.valid {
				t.Fatalf("page problem = %q, want valid=%t", problem, tc.valid)
			}
		})
	}
}

func TestSessionList_PageTotalConsistent(t *testing.T) {
	t.Parallel()
	baseURL, token := mustWebEnv(t)

	first := fetchPage(t, baseURL, token, 1)
	second := fetchPage(t, baseURL, token, 2)

	if first != second {
		t.Fatalf("total changed across pages: page1=%d page2=%d", first, second)
	}
}
