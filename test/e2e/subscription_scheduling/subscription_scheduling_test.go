// Package subscription_scheduling 验证订阅调度二期的会话识别与缓存感知亲和（端到端）。
//
// 环境变量（缺省 skip）：
//   - BASE_URL              API 根地址
//   - API_KEY               代理密钥
//   - JWT_TOKEN             管理员 JWT（审计与会话查询）
//   - ARIS_E2E_OAUTH_MODEL  由订阅端点承载的 Anthropic Messages 别名（每次运行只发两次极短请求）
//   - E2E_ALLOW_LIVE=1      允许对生产域名目标执行（缺省拒绝，见 e2eguard）
//
// 流程：同一 x-claude-code-session-id + 子代理头先发一轮普通请求（收尾写入亲和），
// 再发一轮工具回合请求（轮内必粘）→ 两条审计记录落在同一端点；
// 会话 metadata 带 aris_client_session_id / aris_agent_id / aris_parent_agent_id。
package subscription_scheduling

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/test/e2e/e2eguard"
)

const (
	e2eHTTPTimeout = 90 * time.Second
	e2ePollTimeout = 30 * time.Second
	e2ePollEvery   = time.Second
	e2eAgentID     = "agent-e2e"
	e2eParentID    = "root-e2e"
)

type e2eEnv struct {
	baseURL, apiKey, jwtToken, model string
}

func mustEnv(t *testing.T) e2eEnv {
	t.Helper()
	env := e2eEnv{
		baseURL:  strings.TrimRight(os.Getenv("BASE_URL"), "/"),
		apiKey:   os.Getenv("API_KEY"),
		jwtToken: os.Getenv("JWT_TOKEN"),
		model:    os.Getenv("ARIS_E2E_OAUTH_MODEL"),
	}
	if env.baseURL == "" || env.apiKey == "" || env.jwtToken == "" || env.model == "" {
		t.Skip("BASE_URL, API_KEY, JWT_TOKEN and ARIS_E2E_OAUTH_MODEL are required for subscription scheduling e2e")
	}
	e2eguard.GuardLiveTarget(t, env.baseURL)
	return env
}

func loadRequest(t *testing.T, name, model, marker string) string {
	t.Helper()
	raw, err := os.ReadFile("./fixtures/requests/" + name + ".json")
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return strings.NewReplacer("{{MODEL}}", model, "{{MARKER}}", marker).Replace(string(raw))
}

func doJSON(t *testing.T, req *http.Request) (responseBody []byte, traceID string) {
	t.Helper()
	rsp, err := (&http.Client{Timeout: e2eHTTPTimeout}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer rsp.Body.Close()
	body, readErr := io.ReadAll(rsp.Body)
	if readErr != nil {
		t.Fatalf("read %s %s: %v", req.Method, req.URL.Path, readErr)
	}
	if rsp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s status=%d body=%s trace=%s", req.Method, req.URL.Path, rsp.StatusCode, body, rsp.Header.Get(constant.HTTPHeaderTraceID))
	}
	return body, rsp.Header.Get(constant.HTTPHeaderTraceID)
}

func sendMessage(t *testing.T, env e2eEnv, body, session string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), e2eHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.baseURL+"/api/anthropic/v1/messages", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+env.apiKey)
	req.Header.Set(constant.HTTPHeaderClaudeCodeSessionID, session)
	req.Header.Set(constant.HTTPHeaderClaudeCodeAgentID, e2eAgentID)
	req.Header.Set(constant.HTTPHeaderClaudeCodeParentAgentID, e2eParentID)
	_, trace := doJSON(t, req)
	return trace
}

func getWeb(t *testing.T, env e2eEnv, path string, q url.Values, out any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), e2eHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.baseURL+path+"?"+q.Encode(), http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+env.jwtToken)
	body, _ := doJSON(t, req)
	if err := sonic.Unmarshal(body, out); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

// poll 每秒重试 check 直到返回 true 或超时（会话与审计异步落库）。
func poll(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(e2ePollTimeout)
	ticker := time.NewTicker(e2ePollEvery)
	defer ticker.Stop()
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not satisfied within %s", what, e2ePollTimeout)
		}
		<-ticker.C
	}
}

type sessionListRsp struct {
	Sessions []struct {
		ID uint `json:"id"`
	} `json:"sessions"`
}

type sessionMetadataRsp struct {
	Session *struct {
		Metadata map[string]string `json:"metadata"`
	} `json:"session"`
}

// auditEndpoint 只接受精确的 trace；审计 query 同时模糊匹配 trace 和业务模型 ID。
func auditEndpoint(t *testing.T, env e2eEnv, trace string) string {
	t.Helper()
	const pageSize = 2
	for page := 1; ; page++ {
		var rsp dto.ListAuditLogsRsp
		q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(pageSize)}, "query": {trace}}
		getWeb(t, env, "/api/web/v1/audit/model/log/list", q, &rsp)
		for _, log := range rsp.Logs {
			if log.TraceID == trace {
				return log.Endpoint
			}
		}
		if len(rsp.Logs) < pageSize || (rsp.PageInfo != nil && int64(page*pageSize) >= rsp.PageInfo.Total) {
			return ""
		}
	}
}

func auditAffinity(t *testing.T, env e2eEnv, firstTrace, toolTrace string) (bool, error) {
	t.Helper()
	if firstTrace == "" || toolTrace == "" {
		return false, ierr.Newf(ierr.ErrValidation, "missing response trace: first=%q tool=%q", firstTrace, toolTrace)
	}
	if firstTrace == toolTrace {
		return false, ierr.Newf(ierr.ErrValidation, "both requests returned trace %q", firstTrace)
	}
	first := auditEndpoint(t, env, firstTrace)
	tool := auditEndpoint(t, env, toolTrace)
	if first == "" || tool == "" {
		return false, nil // 审计异步写入，尚未拿到两条完整记录。
	}
	if first != tool {
		return false, ierr.Newf(
			ierr.ErrValidation,
			"first trace %q endpoint %q differs from tool trace %q endpoint %q",
			firstTrace, first, toolTrace, tool,
		)
	}
	return true, nil
}

func TestSubscriptionSessionAffinityAndMetadata(t *testing.T) {
	t.Parallel()
	env := mustEnv(t)
	marker := fmt.Sprintf("sched-e2e-%d", time.Now().UnixNano())
	firstTrace := sendMessage(t, env, loadRequest(t, "first_turn", env.model, marker), marker)
	toolTrace := sendMessage(t, env, loadRequest(t, "tool_turn", env.model, marker), marker)

	poll(t, fmt.Sprintf("audit logs for traces %q and %q", firstTrace, toolTrace), func() bool {
		ready, err := auditAffinity(t, env, firstTrace, toolTrace)
		if err != nil {
			t.Fatal(err)
		}
		return ready
	})

	var sessionID uint
	poll(t, "session stored", func() bool {
		var rsp sessionListRsp
		getWeb(t, env, "/api/web/v1/session/list", url.Values{"page": {"1"}, "pageSize": {"5"}, "keyword": {marker}}, &rsp)
		if len(rsp.Sessions) == 0 {
			return false
		}
		sessionID = rsp.Sessions[0].ID
		return true
	})
	var meta sessionMetadataRsp
	getWeb(t, env, "/api/web/v1/session/metadata", url.Values{"id": {strconv.FormatUint(uint64(sessionID), 10)}}, &meta)
	if meta.Session == nil {
		t.Fatal("session metadata missing")
	}
	md := meta.Session.Metadata
	if md[constant.SessionMetadataClientSessionID] != marker || md[constant.SessionMetadataAgentID] != e2eAgentID || md[constant.SessionMetadataParentAgentID] != e2eParentID {
		t.Fatalf("session metadata = %v, want aris_* keys for %s", md, marker)
	}
}
