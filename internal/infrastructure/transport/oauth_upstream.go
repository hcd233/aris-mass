package transport

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	commonutil "github.com/hcd233/aris-mass/internal/common/util"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
)

// 本文件承载订阅账号（OAuth）端点的上游请求特化：headers 补丁与 body 最小改写。
//
// 设计原则（见设计文档 §4.3）：全部字面量取 constant/oauth.go；只做「最小必要集」，
// 被上游拒绝时按差异清单增量补——特化逻辑集中本文件，便于实测迭代。

// ──────────────────────────── Claude（oauth_anthropic）────────────────────────────

// applyAnthropicOAuthUpstream 应用 Claude OAuth 端点的请求头特化。
//
// 必须在 applyPassthroughRequestHeaders 之后调用（本函数负责覆盖/删除透传值）：
//  1. Del x-api-key——中间件是黑名单式透传，客户端带来的 x-api-key（aris 侧密钥）
//     必须在转发前删除，否则会把 aris 的 key 泄漏给上游（安全项）；
//  2. Authorization 覆盖为 Bearer <access token>；
//  3. anthropic-beta 合并（客户端透传值 ∪ oauth 必需值）——覆盖会丢掉客户端的
//     1M context 等 beta；
//  4. UA 覆盖为 Claude CLI 形态、x-app: cli（协议事实）。
func applyAnthropicOAuthUpstream(header http.Header, ep vo.UpstreamEndpoint) {
	header.Del(constant.HTTPHeaderAPIKey)
	header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+ep.APIKey)
	mergeCommaHeader(header, constant.HTTPHeaderAnthropicBeta, constant.OAuthClaudeBetaHeader)
	header.Set(constant.HTTPHeaderUserAgent, constant.OAuthClaudeUserAgent)
	header.Set(constant.HTTPHeaderXApp, constant.OAuthClaudeXApp)
}

// mergeCommaHeader 合并逗号分隔头值（已包含目标值时保持原样）。
//
// 用 Values 聚合全部同名头行：客户端可能发多行 anthropic-beta，只用 Get 取首行
// 会在后续 Set 时丢掉其余行的值。
func mergeCommaHeader(header http.Header, name, value string) {
	parts := make([]string, 0, len(header.Values(name))+1)
	for _, line := range header.Values(name) {
		for part := range strings.SplitSeq(line, constant.CommaSeparator) {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" || slices.Contains(parts, trimmed) {
				continue
			}
			parts = append(parts, trimmed)
		}
	}
	if !slices.Contains(parts, value) {
		parts = append(parts, value)
	}
	header.Del(name)
	header.Set(name, strings.Join(parts, constant.CommaSpaceSeparator))
}

// transformAnthropicOAuthBody 应用 Claude OAuth 端点的 body 特化（最小必要集）：
//  1. system 前置 Claude Code 身份块（string/数组/缺省三态归一为数组）；
//  2. metadata.user_id 补稳定派生值（账号 + 首条 user 文本，同会话多轮稳定）。
//
// body 由 aris 从 dto 序列化而来，故用 dto 反序列化操作再重序列化（字段覆盖度即 DTO 覆盖度）。
func transformAnthropicOAuthBody(body []byte, ep vo.UpstreamEndpoint) ([]byte, error) {
	var req dto.AnthropicCreateMessageReq
	if err := sonic.Unmarshal(body, &req); err != nil {
		return nil, ierr.Wrap(ierr.ErrProxyRequest, err, "decode anthropic body for oauth transform")
	}
	req.System = prependClaudeIdentityBlock(req.System)
	if req.Metadata == nil {
		req.Metadata = &dto.AnthropicMetadata{}
	}
	userID := buildClaudeMetadataUserID(ep.OAuthAccountID, firstUserText(req.Messages))
	req.Metadata.UserID = &userID
	return commonutil.MarshalSortedJSON(&req)
}

// prependClaudeIdentityBlock 在 system 首位插入 Claude Code 身份块。
//
// 上游按 system 首块判定调用端身份（协议事实）；原 system 内容不作迁移，仅前置。
// 客户端本身就是 Claude Code 时 system 已含同一段声明，此时保持原样——重复插入会
// 改变 prompt 语义，也可能被上游判定为异常调用。
func prependClaudeIdentityBlock(content *dto.AnthropicMessageContent) *dto.AnthropicMessageContent {
	if hasClaudeIdentityBlock(content) {
		return content
	}
	identityText := constant.OAuthClaudeSystemBlock
	identity := &dto.AnthropicContentBlock{Type: enum.AnthropicContentBlockTypeText, Text: &identityText}
	if content == nil {
		return &dto.AnthropicMessageContent{Blocks: []*dto.AnthropicContentBlock{identity}}
	}
	blocks := make([]*dto.AnthropicContentBlock, 0, len(content.Blocks)+2)
	blocks = append(blocks, identity)
	if len(content.Blocks) > 0 {
		blocks = append(blocks, content.Blocks...)
	} else if content.Text != "" {
		originalText := content.Text
		blocks = append(blocks, &dto.AnthropicContentBlock{Type: enum.AnthropicContentBlockTypeText, Text: &originalText})
	}
	return &dto.AnthropicMessageContent{Blocks: blocks}
}

// hasClaudeIdentityBlock 判断 system（string 或 blocks 两种形态）是否已声明 Claude Code 身份。
func hasClaudeIdentityBlock(content *dto.AnthropicMessageContent) bool {
	if content == nil {
		return false
	}
	if strings.Contains(content.Text, constant.OAuthClaudeSystemBlock) {
		return true
	}
	for _, block := range content.Blocks {
		if block != nil && block.Text != nil && strings.Contains(*block.Text, constant.OAuthClaudeSystemBlock) {
			return true
		}
	}
	return false
}

// firstUserText 提取首条 user 消息的文本（string 或首个 text 块）；缺失返回空串。
func firstUserText(messages []*dto.AnthropicMessageParam) string {
	for _, message := range messages {
		if message == nil || message.Content == nil || message.Role != enum.RoleUser {
			continue
		}
		if message.Content.Text != "" {
			return message.Content.Text
		}
		for _, block := range message.Content.Blocks {
			if block != nil && block.Text != nil && *block.Text != "" {
				return *block.Text
			}
		}
	}
	return ""
}

// claudeMetadataUserIDToken Claude metadata.user_id 载荷（协议事实：上游据此做账号/会话归因）
type claudeMetadataUserIDToken struct {
	DeviceID    string `json:"device_id"`
	AccountUUID string `json:"account_uuid"`
	SessionID   string `json:"session_id"`
}

// buildClaudeMetadataUserID 生成稳定派生的 user_id JSON 串（同输入恒同输出，序列化失败返回空串不阻断请求）。
func buildClaudeMetadataUserID(accountRef, firstUser string) string {
	payload, err := sonic.Marshal(claudeMetadataUserIDToken{
		DeviceID:    stableHexDigest(accountRef),
		AccountUUID: accountRef,
		SessionID:   stableHexDigest(accountRef + firstUser),
	})
	if err != nil {
		return ""
	}
	return string(payload)
}

// stableHexDigest 生成稳定的 16 位十六进制摘要（不涉密：仅作上游会话归因的派生标识）
func stableHexDigest(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:8])
}

// ──────────────────────────── Codex（oauth_openai）────────────────────────────

// applyOpenAIOAuthUpstream 应用 Codex OAuth 端点的请求头特化。
//
// Authorization 覆盖为 Bearer <access token>；补 chatgpt-account-id（账号路由）、
// originator/UA（客户端身份协议事实）、accept: text/event-stream（Codex 仅支持流式）。
// Del x-api-key 与 Claude 分支同理：黑名单式透传会把 aris 侧密钥带给上游（安全项）。
//
// cacheKey 非空且客户端未带 session_id 时补 session_id 头：ChatGPT 后端按它（及 body 的
// prompt_cache_key）做缓存路由，Codex CLI 两者恒发送；Chat 兼容路由的客户端都不带，
// 缺失时请求随机落到不同后端，前缀缓存基本不命中。
func applyOpenAIOAuthUpstream(header http.Header, ep vo.UpstreamEndpoint, cacheKey string) {
	header.Del(constant.HTTPHeaderAPIKey)
	if cacheKey != "" && header.Get(constant.HTTPHeaderCodexSessionID) == "" {
		header.Set(constant.HTTPHeaderCodexSessionID, cacheKey)
	}
	header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+ep.APIKey)
	header.Set(constant.HTTPHeaderChatGPTAccountID, ep.OAuthAccountID)
	header.Set(constant.HTTPHeaderOriginator, constant.OAuthCodexOriginator)
	header.Set(constant.HTTPHeaderUserAgent, constant.OAuthCodexUserAgent)
	header.Set(constant.HTTPHeaderAccept, constant.HTTPContentTypeEventStream)
}

// transformCodexOAuthBody 应用 Codex OAuth 端点的 body 特化（最小必要集，规格 §4.3）：
//  1. 强制 store=false、stream=true（Codex 后端约束）；
//  2. 删除上游不接受的字段——在 DTO 上逐一置 nil（omitempty 后不再输出）。
//     规格 §4.3 删除清单：max_output_tokens / max_completion_tokens / temperature / top_p /
//     frequency_penalty / presence_penalty / user / metadata / prompt_cache_retention /
//     safety_identifier / stream_options / truncation / stop_sequences。
//     其中 max_completion_tokens / frequency_penalty / presence_penalty / stop_sequences
//     不在本 DTO 内，往返序列化时自然消失，所以下面只置 DTO 覆盖的 9 项
//     （评审发现：仅清 3 项会漏掉 metadata/truncation 等客户端可能携带的字段）；
//  3. reasoning 恒发送并补 summary（见 ensureCodexReasoningSummary），
//     include 恒含 "reasoning.encrypted_content"——与 Codex CLI 请求形态一致；
//  4. 客户端未带 prompt_cache_key 时按「账号 + 首条 user 文本」派生稳定值（同会话多轮不变），
//     返回最终的 cache key 供请求头 session_id 复用。
//
// instructions 保持客户端原值（未带则不填）：不引入来源不明的默认文本，
// 若实测上游拒绝空 instructions，再从 Apache-2.0 许可的 openai/codex 取文案补充。
func transformCodexOAuthBody(body []byte, ep vo.UpstreamEndpoint) (out []byte, cacheKey string, err error) {
	var req dto.OpenAICreateResponseReq
	if err := sonic.Unmarshal(body, &req); err != nil {
		return nil, "", ierr.Wrap(ierr.ErrProxyRequest, err, "decode codex body for oauth transform")
	}
	storeFalse := false
	streamTrue := true
	req.Store = &storeFalse
	req.Stream = &streamTrue

	// 删除清单中 DTO 存在的字段（其余如 frequency_penalty 不在 DTO，往返自然消失）
	req.MaxOutputTokens = nil
	req.Temperature = nil
	req.TopP = nil
	req.Metadata = nil
	req.User = nil
	req.PromptCacheRetention = nil
	req.SafetyIdentifier = nil
	req.StreamOptions = nil
	req.Truncation = nil

	req.Reasoning = ensureCodexReasoningSummary(req.Reasoning)
	if !slices.Contains(req.Include, constant.OAuthCodexReasoningEncryptedInclude) {
		req.Include = append(req.Include, constant.OAuthCodexReasoningEncryptedInclude)
	}
	if lo.FromPtr(req.PromptCacheKey) == "" {
		if seed := firstUserTextResponse(req.Input); seed != "" {
			req.PromptCacheKey = lo.ToPtr(uuid.NewSHA1(uuid.NameSpaceOID, []byte(ep.OAuthAccountID+constant.AffinityKeySeparator+seed)).String())
		}
	}
	out, err = commonutil.MarshalSortedJSON(&req)
	return out, lo.FromPtr(req.PromptCacheKey), err
}

// firstUserTextResponse 提取 Responses 请求首条 user 消息文本（多模态取 text parts 拼接）。
func firstUserTextResponse(input *dto.ResponseInput) string {
	if input == nil {
		return ""
	}
	if input.Text != "" {
		return input.Text
	}
	for _, item := range input.Items {
		if item == nil || lo.FromPtr(item.Role) != enum.RoleUser || item.Content == nil {
			continue
		}
		if item.Content.Text != "" {
			return item.Content.Text
		}
		var b strings.Builder
		for _, part := range item.Content.Parts {
			if part != nil && part.Text != nil {
				b.WriteString(*part.Text)
			}
		}
		return b.String()
	}
	return ""
}

// ensureCodexReasoningSummary 补 reasoning.summary=auto（客户端已指定则保留）。
//
// Codex 上游只在请求带 summary 时才流式返回推理摘要；不带时 Chat 兼容路由与落库
// 都拿不到 reasoning_content。effort=none 不产生推理，不补。
func ensureCodexReasoningSummary(reasoning *dto.ResponseReasoningConfig) *dto.ResponseReasoningConfig {
	if reasoning == nil {
		reasoning = &dto.ResponseReasoningConfig{}
	}
	if reasoning.Summary == nil && lo.FromPtr(reasoning.Effort) != enum.ReasoningEffortNone {
		reasoning.Summary = lo.ToPtr(enum.ResponseReasoningSummaryAuto)
	}
	return reasoning
}
