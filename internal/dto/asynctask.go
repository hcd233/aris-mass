package dto

import (
	"context"
	"fmt"
	"time"

	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/common/vo"
)

// MessageStoreTask 消息存储任务
type MessageStoreTask struct {
	Ctx        context.Context
	APIKeyName string
	// APIKeyID 归属 API Key ID（鉴权唯一依据；名称仅用于展示）
	APIKeyID     uint
	ModelID      string
	Messages     []*vo.UnifiedMessage // 统一消息格式列表
	OutputCount  int                  // 本次上游产生的尾部消息数；纯历史采集为零，Responses 可有多条
	Tools        []*vo.UnifiedTool    // 统一工具格式列表
	InputTokens  int                  // 上游返回的输入token数
	OutputTokens int                  // 上游返回的输出token数
	Metadata     map[string]string    // 请求元数据
}

// ModelCallAuditTask 模型调用审计任务
type ModelCallAuditTask struct {
	Ctx                         context.Context
	ModelID                     string
	UpstreamProtocol            string
	APIProtocol                 string
	Endpoint                    string
	InputTokens                 int
	OutputTokens                int
	CacheCreationInputTokens    int
	CacheCreation1hInputTokens  int
	CacheCreation12hInputTokens int
	CacheReadInputTokens        int
	FirstTokenLatencyMs         int64
	StreamDurationMs            int64
	UpstreamStatusCode          int
	ErrorMessage                string
	CostMicro                   *int64
	InputCostMicro              *int64
	OutputCostMicro             *int64
	CacheCreateCostMicro        *int64
	CacheReadCostMicro          *int64
	UncachedInputCostMicro      *int64
	CacheWriteLongCostMicro     *int64
	CacheCostStatus             string
	PricingCurrency             string
	CreatedAt                   time.Time
	Routing                     *model.RoutingHistory

	// CacheUsageIncomplete 上游分档冲突或越界，费用仅保留可用的非负统计。
	CacheUsageIncomplete bool
	// CacheWriteTTLUnknown 上游只给写入总量、未给时长分档。
	CacheWriteTTLUnknown bool
}

// SetTokensFromOpenAIUsage 从 OpenAI Usage 设置 token 计数。
//
// OpenAI 语义下 prompt_tokens 为含 cached_tokens 的输入总量（cached 是它的子集），
// 而审计与计费按「输入/输出/缓存创建/缓存读取」互斥四维口径，
// 故 InputTokens 落净输入（prompt_tokens − cached）。
func (t *ModelCallAuditTask) SetTokensFromOpenAIUsage(usage *OpenAICompletionUsage) {
	if usage == nil {
		return
	}
	t.InputTokens = usage.PromptTokens
	t.OutputTokens = usage.CompletionTokens
	switch {
	case usage.PromptCacheHitTokens != nil && *usage.PromptCacheHitTokens > 0:
		t.CacheReadInputTokens = *usage.PromptCacheHitTokens
	case usage.PromptTokensDetails != nil && usage.PromptTokensDetails.CachedTokens != nil && *usage.PromptTokensDetails.CachedTokens > 0:
		t.CacheReadInputTokens = *usage.PromptTokensDetails.CachedTokens
	}
	t.InputTokens = max(t.InputTokens-t.CacheReadInputTokens, 0)
}

// SetTokensFromAnthropicUsage 从 Anthropic Message Usage 设置 token 计数。
//
// Anthropic 官方语义 input_tokens 不含缓存两维，四维天然互斥、无需归一化；
// DeepSeek 风格 usage（prompt_cache_hit_tokens 与 prompt_cache_miss_tokens 成对出现、
// input_tokens 含命中部分）才需落净输入。
func (t *ModelCallAuditTask) SetTokensFromAnthropicUsage(msg *AnthropicMessage) {
	if msg == nil || msg.Usage == nil {
		return
	}
	t.InputTokens = msg.Usage.InputTokens
	t.OutputTokens = msg.Usage.OutputTokens
	var detail5m, detail1h int
	if cc := msg.Usage.CacheCreation; cc != nil {
		detail5m, detail1h = lo.FromPtr(cc.Ephemeral5mInputTokens), lo.FromPtr(cc.Ephemeral1hInputTokens)
	}
	if detail5m+detail1h > 0 {
		// 新版 cache_creation 明细：总量 = 5m + 1h（明细优先于总量字段）
		t.CacheCreation1hInputTokens = detail1h
		t.CacheCreationInputTokens = detail5m + detail1h
	} else {
		// 旧版仅总量字段，或兼容上游回了空/全零明细对象：全部归 5m 档（1h=0），不把总量清零
		t.CacheCreationInputTokens = lo.FromPtr(msg.Usage.CacheCreationInputTokens)
	}
	switch {
	case msg.Usage.PromptCacheHitTokens != nil && *msg.Usage.PromptCacheHitTokens > 0:
		t.CacheReadInputTokens = *msg.Usage.PromptCacheHitTokens
		if msg.Usage.PromptCacheMissTokens != nil {
			t.InputTokens = max(t.InputTokens-t.CacheReadInputTokens, 0)
		}
	case msg.Usage.CacheReadInputTokens != nil && *msg.Usage.CacheReadInputTokens > 0:
		t.CacheReadInputTokens = *msg.Usage.CacheReadInputTokens
	}
}

// SetTokensFromResponseUsage 从 Response API 响应设置 token 计数。
//
// input_tokens 同时包含缓存读写。两项从净输入扣除；总量与分档明细同时存在时以总量为准，
// 冲突、越界或负值钳制为非负值并标记用量不完整。只有总量时标记时长未知。
func (t *ModelCallAuditTask) SetTokensFromResponseUsage(rsp *OpenAICreateResponseRsp) {
	if rsp == nil || rsp.Usage == nil {
		return
	}
	usage := rsp.Usage
	details := usage.InputTokensDetails
	input := max(usage.InputTokens, 0)
	incomplete := usage.InputTokens < 0
	t.OutputTokens = usage.OutputTokens

	readRaw := lo.FromPtr(usage.PromptCacheHitTokens)
	if readRaw <= 0 && details != nil {
		readRaw = details.CachedTokens
	}
	if readRaw > input {
		incomplete = true
	}
	t.CacheReadInputTokens = min(max(readRaw, 0), input)
	remaining := input - t.CacheReadInputTokens

	var detail30m, detail12h int
	hasDetails := details != nil && details.CacheWriteTokensDetails != nil
	if hasDetails {
		detail30m = details.CacheWriteTokensDetails.TTL30mTokens
		detail12h = details.CacheWriteTokensDetails.TTL12hTokens
		if detail30m < 0 || detail12h < 0 {
			incomplete = true
		}
	}
	var total int
	hasTotal := details != nil && details.CacheWriteTokens != nil
	if hasTotal {
		total = *details.CacheWriteTokens
		if total < 0 {
			incomplete = true
		}
	}

	var write, write12h int
	switch {
	case hasTotal && hasDetails:
		if detail30m+detail12h != total {
			incomplete = true
		}
		write, write12h = total, detail12h
	case hasDetails:
		write, write12h = detail30m+detail12h, detail12h
	case hasTotal:
		write = total
		t.CacheWriteTTLUnknown = total > 0
	}
	if write > remaining {
		incomplete = true
	}
	write = min(max(write, 0), remaining)
	if write12h > write {
		incomplete = true
		write12h = write
	}
	t.CacheCreationInputTokens = write
	t.CacheCreation12hInputTokens = max(write12h, 0)
	t.InputTokens = remaining - write
	t.CacheUsageIncomplete = incomplete
}

// SetTokensFromDecisionUsage 从 Decision API 响应设置 token 计数。
//
// input_tokens_details 下的 cached_tokens / cache_write_tokens 按「input_tokens 的子集」口径处理
// （与字段自身归属一致），故 InputTokens 落净输入（input − cached − cache_write），
// 保证「净输入 + 缓存创建 + 缓存读取 = 上游输入总量」的四维互斥不变量。
func (t *ModelCallAuditTask) SetTokensFromDecisionUsage(rsp *OpenAIDecisionRsp) {
	if rsp == nil || rsp.Usage == nil {
		return
	}
	t.InputTokens = rsp.Usage.InputTokens
	t.OutputTokens = rsp.Usage.OutputTokens
	if details := rsp.Usage.InputTokensDetails; details != nil {
		t.CacheReadInputTokens = details.CachedTokens
		t.CacheCreationInputTokens = details.CacheWriteTokens
	}
	t.InputTokens = max(t.InputTokens-t.CacheReadInputTokens-t.CacheCreationInputTokens, 0)
}

// SetErrorFromResponseStatus 将 Response API 终态中的 in-band 失败/未完成原因
// 注入到审计任务 ErrorMessage。
//
// 场景：上游 HTTP 200 正常返回，但 Response 对象 status=failed 或
// status=incomplete，此时 ExtractUpstreamStatusAndError 只能看到 HTTP
// 层，拿到的是成功；网关需要从响应对象本身抽取失败/未完成原因（error.message
// 或 incomplete_details.reason），审计仪表盘才能区分"业务失败"和"成功"。
// 若 t.ErrorMessage 已非空（传输层已经报错），则不覆盖。
func (t *ModelCallAuditTask) SetErrorFromResponseStatus(rsp *OpenAICreateResponseRsp) {
	if rsp == nil || t.ErrorMessage != "" {
		return
	}
	switch rsp.Status {
	case enum.ResponseStatusFailed:
		if rsp.Error != nil && rsp.Error.Message != "" {
			t.ErrorMessage = fmt.Sprintf(constant.ResponseFailedAuditReasonTemplate, rsp.Error.Message)
			return
		}
		t.ErrorMessage = constant.ResponseFailedAuditReason
	case enum.ResponseStatusIncomplete:
		if rsp.IncompleteDetails != nil && rsp.IncompleteDetails.Reason != "" {
			t.ErrorMessage = fmt.Sprintf(constant.ResponseIncompleteAuditReasonTemplate, rsp.IncompleteDetails.Reason)
			return
		}
		t.ErrorMessage = constant.ResponseIncompleteAuditReason
	}
}

// DemoAccessAuditTask Demo 访问审计异步落库任务
type DemoAccessAuditTask struct {
	Ctx       context.Context
	Action    string // login / login_denied / module_access / module_denied
	Module    string // demo 模块名；login 类为空串
	Path      string // 请求路径
	IP        string // 客户端 IP
	UserAgent string // User-Agent
	Reason    string // 拒绝原因；成功时为空串
}
