package affinity

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/dto"
)

func withHeaders(kv map[string]string) context.Context {
	return context.WithValue(context.Background(), constant.CtxKeyPassthroughHeaders, kv)
}

// TestClientSessionRecognizesNativeHeaders 9 种客户端原生会话头都能识别（头名大小写不敏感，含 Fiber 规范化后的写法）。
func TestClientSessionRecognizesNativeHeaders(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"X-Opencode-Session", "X-Session-Id", "X-Session-Affinity", "Session_id", "Session-Id",
		"X-Claude-Code-Session-Id", "X-Conversation-Id", "X-Deepseek-Harness-Session-Id", "X-Grok-Session-Id",
	} {
		if got := usecase.ClientSessionOf(withHeaders(map[string]string{strings.ToLower(name): "s-1"})).SessionID; got != "s-1" {
			t.Fatalf("%s: SessionID = %q, want s-1", name, got)
		}
	}
}

// TestClientSessionPriority 一期的两个会话头保持最高优先级，存量客户端的亲和键不变。
func TestClientSessionPriority(t *testing.T) {
	t.Parallel()
	got := usecase.ClientSessionOf(withHeaders(map[string]string{
		"X-Claude-Code-Session-Id": "cc",
		"X-Session-Id":             "legacy",
		"Session_id":               "codex",
	}))
	if got.SessionID != "legacy" {
		t.Fatalf("SessionID = %q, want legacy", got.SessionID)
	}
}

// TestClientSessionGrokSummary Grok 回合摘要请求（conv-id 与 session-id 不同）视为没有会话头。
func TestClientSessionGrokSummary(t *testing.T) {
	t.Parallel()
	summary := usecase.ClientSessionOf(withHeaders(map[string]string{"X-Grok-Session-Id": "g1", "X-Grok-Conv-Id": "turn-summary-1"}))
	turn := usecase.ClientSessionOf(withHeaders(map[string]string{"X-Grok-Session-Id": "g1", "X-Grok-Conv-Id": "g1"}))
	if summary.SessionID != "" || turn.SessionID != "g1" {
		t.Fatalf("summary = %q turn = %q, want \"\" and g1", summary.SessionID, turn.SessionID)
	}
}

// TestClientSessionTruncatedAndSubagent 会话值截断到 128 字符；子代理的亲和键与主对话分开。
func TestClientSessionTruncatedAndSubagent(t *testing.T) {
	t.Parallel()
	long := usecase.ClientSessionOf(withHeaders(map[string]string{"X-Claude-Code-Session-Id": strings.Repeat("会", 300)}))
	if n := len([]rune(long.SessionID)); n != constant.SessionHeaderValueMaxLen {
		t.Fatalf("truncated runes = %d, want %d", n, constant.SessionHeaderValueMaxLen)
	}

	mainCtx := withHeaders(map[string]string{"X-Claude-Code-Session-Id": "cc-1"})
	subCtx := withHeaders(map[string]string{
		"X-Claude-Code-Session-Id":      "cc-1",
		"X-Claude-Code-Agent-Id":        "agent-a",
		"X-Claude-Code-Parent-Agent-Id": "root",
	})
	mainKey, _ := usecase.AffinityKey(mainCtx, "claude", "hi")
	subKey, _ := usecase.AffinityKey(subCtx, "claude", "hi")
	if mainKey == "" || mainKey == subKey {
		t.Fatalf("main = %q sub = %q, want different non-empty keys", mainKey, subKey)
	}
	sub := usecase.ClientSessionOf(subCtx)
	if sub.AgentID != "agent-a" || sub.ParentAgentID != "root" {
		t.Fatalf("sub session = %+v", sub)
	}
}

// TestIsToolTurn 三种协议的「agent 回传工具结果」判定。
func TestIsToolTurn(t *testing.T) {
	t.Parallel()
	if !usecase.IsToolTurnChat([]*dto.OpenAIChatCompletionMessageParam{{Role: enum.RoleUser}, {Role: enum.RoleTool}}) {
		t.Fatal("chat: 末条 role=tool 应为工具回合")
	}
	if usecase.IsToolTurnChat([]*dto.OpenAIChatCompletionMessageParam{{Role: enum.RoleTool}, {Role: enum.RoleUser}}) {
		t.Fatal("chat: 末条 user 不是工具回合")
	}

	toolResult := &dto.AnthropicMessageParam{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Blocks: []*dto.AnthropicContentBlock{{Type: enum.AnthropicContentBlockTypeToolResult}}}}
	plain := &dto.AnthropicMessageParam{Role: enum.RoleUser, Content: &dto.AnthropicMessageContent{Text: "hi"}}
	if !usecase.IsToolTurnAnthropic([]*dto.AnthropicMessageParam{plain, toolResult}) || usecase.IsToolTurnAnthropic([]*dto.AnthropicMessageParam{toolResult, plain}) {
		t.Fatal("anthropic: 仅末条 user 含 tool_result 时为工具回合")
	}

	output, message := enum.ResponseInputItemTypeFunctionCallOutput, "message"
	if !usecase.IsToolTurnResponse(&dto.ResponseInput{Items: []*dto.ResponseInputItem{{Type: &message}, {Type: &output}}}) {
		t.Fatal("responses: 末项 function_call_output 应为工具回合")
	}
	if usecase.IsToolTurnResponse(&dto.ResponseInput{Text: "hi"}) || usecase.IsToolTurnResponse(nil) {
		t.Fatal("responses: 纯文本输入不是工具回合")
	}
}

func mustEndpoint(t *testing.T, openaiBase string, auth enum.EndpointAuthType) *aggregate.Endpoint {
	t.Helper()
	apiKey := "k"
	if auth.IsOAuth() {
		apiKey = ""
	}
	ep, err := aggregate.CreateEndpoint(1, "ep", openaiBase, "", apiKey, false, true, false, false, auth)
	if err != nil {
		t.Fatalf("CreateEndpoint: %v", err)
	}
	return ep
}

// TestAffinityStay 亲和价值 = 缓存读写；OpenAI 系首轮按净输入计；写过 1h 缓存、ChatGPT 订阅、DeepSeek 保持 1 小时。
func TestAffinityStay(t *testing.T) {
	t.Parallel()
	plain := mustEndpoint(t, "https://api.example.com/v1", enum.EndpointAuthAPIKey)
	cases := []struct {
		name  string
		task  dto.ModelCallAuditTask
		ep    *aggregate.Endpoint
		worth int
		ttl   time.Duration
	}{
		{"anthropic cache read", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolAnthropicMessage, CacheReadInputTokens: 1500, CacheCreationInputTokens: 500}, plain, 2000, constant.AffinityTTL},
		{"anthropic 1h write", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolAnthropicMessage, CacheCreationInputTokens: 3000, CacheCreation1hInputTokens: 3000}, plain, 3000, constant.AffinityHourTTL},
		{"anthropic no cache", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolAnthropicMessage, InputTokens: 5000}, plain, 0, constant.AffinityTTL},
		{"openai first turn", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolOpenAIResponse, InputTokens: 5000}, plain, 5000, constant.AffinityTTL},
		{"openai short prompt", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolOpenAIChatCompletion, InputTokens: 500}, plain, 0, constant.AffinityTTL},
		{"chatgpt subscription", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolOpenAIResponse, CacheReadInputTokens: 2000}, mustEndpoint(t, "https://chatgpt.com/backend-api/codex", enum.EndpointAuthOAuthOpenAI), 2000, constant.AffinityHourTTL},
		{"deepseek", dto.ModelCallAuditTask{UpstreamProtocol: enum.ProtocolOpenAIChatCompletion, CacheReadInputTokens: 2000}, mustEndpoint(t, "https://api.deepseek.com/v1", enum.EndpointAuthAPIKey), 2000, constant.AffinityHourTTL},
	}
	for _, c := range cases {
		worth, ttl := usecase.AffinityStay(&c.task, c.ep)
		if worth != c.worth || ttl != c.ttl {
			t.Fatalf("%s: worth=%d ttl=%v, want %d %v", c.name, worth, ttl, c.worth, c.ttl)
		}
	}
}
