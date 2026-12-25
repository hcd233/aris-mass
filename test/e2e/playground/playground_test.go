// Package playground 验证 Playground 调试链路：转发成功、审计留痕、会话不落地。
//
// 环境变量：
//   - BASE_URL     API 根地址（必填）
//   - ADMIN_TOKEN  管理员 JWT（必填）
//   - USER_TOKEN   普通用户 JWT（必填，playground 要求权限 ≥ user）
//   - USER_API_KEY_ID USER_TOKEN 用户名下的 API Key ID（必填，playground 调用按该 Key 归属审计）
//   - DEMO_TOKEN   Demo JWT（可选，验证 demo 被拒）
//
// 进程内的归属/越权守护见 test/e2e/playground_attribution（无需外部环境）。
//
// 假上游由本地 httptest 提供；启用 URL 防护的隔离服务需通过 E2E_UPSTREAM_HOST 同端口访问测试入口。
// 用例会真实创建/删除 endpoint 与 model，经 e2eguard 拒绝误打生产。
package playground

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/test/e2e/e2eguard"
	"github.com/hcd233/aris-mass/test/e2e/proxyfixture"
)

type env struct {
	baseURL    string
	adminToken string
	userToken  string
	userKeyID  string
	demoToken  string
}

func mustE2EEnv(t *testing.T) env {
	t.Helper()
	baseURL := os.Getenv("BASE_URL")
	adminToken := os.Getenv("ADMIN_TOKEN")
	userToken := os.Getenv("USER_TOKEN")
	userKeyID := os.Getenv("USER_API_KEY_ID")
	if baseURL == "" || adminToken == "" || userToken == "" || userKeyID == "" {
		t.Skip("BASE_URL, ADMIN_TOKEN, USER_TOKEN and USER_API_KEY_ID are required for e2e test")
	}
	e2eguard.GuardLiveTarget(t, baseURL)
	return env{
		baseURL:    strings.TrimRight(baseURL, "/"),
		adminToken: adminToken,
		userToken:  userToken,
		userKeyID:  userKeyID,
		demoToken:  os.Getenv("DEMO_TOKEN"),
	}
}

// TestPlaygroundChat 转发成功 + 审计有记录 + 会话不落地。
func TestPlaygroundChat(t *testing.T) {
	t.Parallel()
	e := mustE2EEnv(t)
	admin := proxyfixture.Client{BaseURL: e.baseURL, Token: e.adminToken}
	user := proxyfixture.Client{BaseURL: e.baseURL, Token: e.userToken}
	var me dto.GetCurUserRsp
	user.Get(t, "user/current", &me)
	if me.User == nil || me.User.ID == 0 {
		t.Fatal("missing playground user id")
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-playground","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(upstream.Close)

	// 管理员默认创建的私有端点对普通用户不可见，代建到调用者名下。
	alias := "playground-alias-" + strings.ToLower(rand.Text())
	admin.CreateRoute(t, proxyfixture.Route{Alias: alias, Upstream: upstream, OwnerUserID: &me.User.ID})
	path := "/api/web/v1/playground/chat?apiKeyID=" + url.QueryEscape(e.userKeyID)
	user.Chat(t, path, alias, "chatcmpl-playground", 0)

	filter := "?page=1&pageSize=10&filter=" + url.QueryEscape("model:"+alias)
	waitForAudit(t, user, alias, filter)

	var sessions dto.ListSessionsRsp
	user.Get(t, "session/list"+filter, &sessions)
	if sessions.PageInfo == nil || sessions.PageInfo.Page != 1 || sessions.PageInfo.PageSize != 10 {
		t.Fatal("invalid session pagination")
	}
	if sessions.PageInfo.Total != 0 || len(sessions.Sessions) != 0 {
		t.Fatal("playground must not persist a session")
	}

	if e.demoToken != "" {
		demo := proxyfixture.Client{BaseURL: e.baseURL, Token: e.demoToken}
		demo.Chat(t, path, alias, "", 10002)
		// 不传 Key：普通用户进入参数校验，Demo 必须更早被权限中间件拒绝。
		user.Chat(t, "/api/web/v1/playground/chat", alias, "", 10006)
		demo.Chat(t, "/api/web/v1/playground/chat", alias, "", 10002)
	}
}

func waitForAudit(t *testing.T, user proxyfixture.Client, alias, filter string) {
	t.Helper()
	// 审计异步写入；只有暂时无记录才重试，业务错误立即失败。
	deadline := time.Now().Add(30 * time.Second)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		var audit dto.ListAuditLogsRsp
		user.Get(t, "audit/model/log/list"+filter, &audit)
		for _, item := range audit.Logs {
			if item != nil && item.ModelID == alias {
				if item.IsError {
					t.Fatal("playground audit recorded a failed request")
				}
				return
			}
		}
		<-ticker.C
	}
	t.Fatal("playground audit not found within timeout")
}
