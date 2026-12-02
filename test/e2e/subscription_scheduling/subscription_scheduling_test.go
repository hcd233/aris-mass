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

func doJSON(t *testing.T, req *http.Request) []byte {
	t.Helper()
	rsp, err := (&http.Client{Timeout: e2eHTTPTimeout}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer rsp.Body.Close()
	body, _ := io.ReadAll(rsp.Body) //nolint:errcheck // 读失败时下方状态码断言兜底
	if rsp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s status=%d body=%s trace=%s", req.Method, req.URL.Path, rsp.StatusCode, body, rsp.Header.Get(constant.HTTPHeaderTraceID))
	}
	return body
}

func sendMessage(t *testing.T, env e2eEnv, body, session string) {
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
	doJSON(t, req)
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
	if err := sonic.Unmarshal(doJSON(t, req), out); err != nil {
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

type auditLogsRsp struct {
	Logs []struct {
		Endpoint  string    `json:"endpoint"`
		CreatedAt time.Time `json:"createdAt"`
	} `json:"logs"`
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

func TestSubscriptionSessionAffinityAndMetadata(t *testing.T) {
	t.Parallel()
	env := mustEnv(t)
	marker := fmt.Sprintf("sched-e2e-%d", time.Now().UnixNano())
	started := time.Now()

	sendMessage(t, env, loadRequest(t, "first_turn", env.model, marker), marker)
	sendMessage(t, env, loadRequest(t, "tool_turn", env.model, marker), marker)

	poll(t, "two audit logs on one endpoint", func() bool {
		var rsp auditLogsRsp
		getWeb(t, env, "/api/web/v1/audit/model/log/list", url.Values{"page": {"1"}, "pageSize": {"2"}, "filter": {"model:" + env.model}}, &rsp)
		if len(rsp.Logs) < 2 || rsp.Logs[1].CreatedAt.Before(started.Add(-time.Second)) {
			return false
		}
		if rsp.Logs[0].Endpoint != rsp.Logs[1].Endpoint {
			t.Fatalf("tool turn landed on %q, first turn on %q; want the same endpoint", rsp.Logs[0].Endpoint, rsp.Logs[1].Endpoint)
		}
		return true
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
