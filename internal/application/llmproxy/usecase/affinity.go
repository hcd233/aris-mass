package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	commonutil "github.com/hcd233/aris-mass/internal/common/util"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/util"
)

// ClientSession 客户端在请求头里自报的会话身份。
type ClientSession struct {
	// SessionID 原生会话 ID：按 constant.SessionHeaderNames 优先级取第一个非空值，截断到 128 字符
	SessionID string
	// AgentID Claude Code 子代理 ID（x-claude-code-agent-id）；主对话请求为空
	AgentID string
	// ParentAgentID 派生该子代理的父代理 ID（x-claude-code-parent-agent-id）
	ParentAgentID string
}

// ClientSessionOf 从透传请求头中读取客户端会话身份（头名大小写不敏感）。
//
// Grok Build 的回合摘要请求会带 x-grok-session-id，但 x-grok-conv-id 与之不同；
// 它不是对话的一轮，视为没有会话头。
func ClientSessionOf(ctx context.Context) ClientSession {
	headers := util.GetPassthroughHeaders(ctx)
	if len(headers) == 0 {
		return ClientSession{}
	}
	lower := make(map[string]string, len(headers))
	for name, value := range headers {
		lower[strings.ToLower(name)] = strings.TrimSpace(value)
	}
	get := func(name string) string {
		return commonutil.TruncateRunes(lower[strings.ToLower(name)], constant.SessionHeaderValueMaxLen)
	}
	var s ClientSession
	for _, name := range constant.SessionHeaderNames {
		value := get(name)
		if value != "" && name == constant.HTTPHeaderGrokSessionID {
			if conv := get(constant.HTTPHeaderGrokConvID); conv != "" && conv != value {
				value = ""
			}
		}
		if value != "" {
			s.SessionID = value
			break
		}
	}
	s.AgentID = get(constant.HTTPHeaderClaudeCodeAgentID)
	s.ParentAgentID = get(constant.HTTPHeaderClaudeCodeParentAgentID)
	return s
}

// AffinityKey 组合亲和键：客户端原生会话头优先（子代理请求再拼上子代理 ID，
// 与主对话分开粘住）；无会话头时回退 alias + NUL + 首条 user 文本的指纹（同会话多轮稳定）；
// 两者皆空返回 ok=false（不参与亲和，纯 curl 单轮无粘滞等同现状）。
// 会话头同样取摘要：其长度与内容由客户端控制，不能直接拼进 Redis key。
//
//   - ctx：请求上下文（读取 CtxKeyPassthroughHeaders 会话头）
//   - alias：模型别名
//   - firstUserText：首条 user 消息文本（多模态取 text parts 拼接，无 text 传空）
//   - 返回 string：亲和键（16 位十六进制摘要）
//   - 返回 bool：false=无亲和键
func AffinityKey(ctx context.Context, alias, firstUserText string) (string, bool) {
	if s := ClientSessionOf(ctx); s.SessionID != "" {
		if s.AgentID != "" {
			return affinityDigest(s.SessionID + constant.AffinityKeySeparator + s.AgentID), true
		}
		return affinityDigest(s.SessionID), true
	}
	if firstUserText == "" {
		return "", false
	}
	return affinityDigest(alias + constant.AffinityKeySeparator + firstUserText), true
}

func affinityDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// AffinityStay 由一次成功调用的用量推算亲和价值与保持时长（即对话缓存变冷前的时间）。
//
// 价值 = 缓存读取 + 缓存写入（审计四维 token 已归一化为互斥口径）。OpenAI 系上游是自动前缀
// 缓存，首轮既不报读取也不报写入，但确实缓存了本次 prompt，因此价值为 0 且净输入达到门槛时
// 按净输入计。写过 1h 缓存、ChatGPT 订阅与 DeepSeek 官方 API 的缓存保留约 1 小时，其余 5 分钟。
// ponytail: 只看本次是否写了 1h 缓存，不追踪更早写入的 1h 段；需要时在亲和值里多存一个 1h 写入时间。
func AffinityStay(task *dto.ModelCallAuditTask, ep *aggregate.Endpoint) (worth int, ttl time.Duration) {
	worth = task.CacheReadInputTokens + task.CacheCreationInputTokens
	openAIFamily := task.UpstreamProtocol == enum.ProtocolOpenAIChatCompletion || task.UpstreamProtocol == enum.ProtocolOpenAIResponse
	if worth == 0 && openAIFamily && task.InputTokens >= constant.AffinityWorthMinTokens {
		worth = task.InputTokens
	}
	ttl = constant.AffinityTTL
	if task.CacheCreation1hInputTokens > 0 || ep.AuthType() == enum.EndpointAuthOAuthOpenAI || isDeepSeekEndpoint(ep) {
		ttl = constant.AffinityHourTTL
	}
	return worth, ttl
}

func isDeepSeekEndpoint(ep *aggregate.Endpoint) bool {
	return slices.ContainsFunc([]string{ep.OpenaiBaseURL(), ep.AnthropicBaseURL()}, func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && strings.EqualFold(u.Hostname(), constant.AffinityDeepSeekHost)
	})
}

// IsToolTurnChat Chat 请求是否是 agent 回传工具结果（最后一条消息 role=tool）。
func IsToolTurnChat(msgs []*dto.OpenAIChatCompletionMessageParam) bool {
	return len(msgs) > 0 && msgs[len(msgs)-1] != nil && msgs[len(msgs)-1].Role == enum.RoleTool
}

// IsToolTurnAnthropic Messages 请求是否是 agent 回传工具结果（最后一条 user 消息含 tool_result 块）。
func IsToolTurnAnthropic(msgs []*dto.AnthropicMessageParam) bool {
	if len(msgs) == 0 {
		return false
	}
	last := msgs[len(msgs)-1]
	if last == nil || last.Role != enum.RoleUser || last.Content == nil {
		return false
	}
	return slices.ContainsFunc(last.Content.Blocks, func(b *dto.AnthropicContentBlock) bool {
		return b != nil && b.Type == enum.AnthropicContentBlockTypeToolResult
	})
}

// IsToolTurnResponse Responses 请求是否是 agent 回传工具结果（最后一个 input item 是 function/custom 工具输出）。
func IsToolTurnResponse(input *dto.ResponseInput) bool {
	if input == nil || len(input.Items) == 0 {
		return false
	}
	last := input.Items[len(input.Items)-1]
	if last == nil || last.Type == nil {
		return false
	}
	return *last.Type == enum.ResponseInputItemTypeFunctionCallOutput || *last.Type == enum.ResponseInputItemTypeCustomToolCallOutput
}

// withClientSession 把客户端会话身份写进会话 metadata 的保留键（复制后写入，不改动请求体的 map）。
func withClientSession(ctx context.Context, metadata map[string]string) map[string]string {
	s := ClientSessionOf(ctx)
	if s.SessionID == "" && s.AgentID == "" {
		return metadata
	}
	out := make(map[string]string, len(metadata)+3)
	maps.Copy(out, metadata)
	for key, value := range map[string]string{
		constant.SessionMetadataClientSessionID: s.SessionID,
		constant.SessionMetadataAgentID:         s.AgentID,
		constant.SessionMetadataParentAgentID:   s.ParentAgentID,
	} {
		if value != "" {
			out[key] = value
		}
	}
	return out
}

// firstUserTextOpenAIChat 提取 chat 请求首条 user 消息文本（多模态取 text parts 拼接，无 text 空串）。
func firstUserTextOpenAIChat(msgs []*dto.OpenAIChatCompletionMessageParam) string {
	for _, m := range msgs {
		if m == nil || m.Role != enum.RoleUser || m.Content == nil {
			continue
		}
		if m.Content.Text != "" {
			return m.Content.Text
		}
		var b strings.Builder
		for _, p := range m.Content.Parts {
			if p != nil && p.Type == enum.ContentPartTypeText && p.Text != nil {
				b.WriteString(*p.Text)
			}
		}
		return b.String()
	}
	return ""
}

// firstUserTextAnthropic 提取 messages 请求首条 user 消息文本（多模态取 text blocks 拼接）。
func firstUserTextAnthropic(msgs []*dto.AnthropicMessageParam) string {
	for _, m := range msgs {
		if m == nil || m.Role != enum.RoleUser || m.Content == nil {
			continue
		}
		if m.Content.Text != "" {
			return m.Content.Text
		}
		var b strings.Builder
		for _, blk := range m.Content.Blocks {
			if blk != nil && blk.Type == enum.AnthropicContentBlockTypeText && blk.Text != nil {
				b.WriteString(*blk.Text)
			}
		}
		return b.String()
	}
	return ""
}

// firstUserTextResponse 提取 response 请求首条 user 输入文本：
// input 为纯字符串时即 user 输入；为 item 数组时取首条 role=user 的浅层 text。
func firstUserTextResponse(input *dto.ResponseInput) string {
	if input == nil {
		return ""
	}
	if input.Text != "" {
		return input.Text
	}
	for _, item := range input.Items {
		if item == nil || item.Role == nil || *item.Role != enum.RoleUser || item.Content == nil {
			continue
		}
		if item.Content.Text != "" {
			return item.Content.Text
		}
		var b strings.Builder
		for _, p := range item.Content.Parts {
			if p != nil && p.Text != nil {
				b.WriteString(*p.Text)
			}
		}
		return b.String()
	}
	return ""
}
