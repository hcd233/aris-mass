package usecase

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
	"go.uber.org/zap"
)

// streamTimer 收敛流式转发路径中重复的「首 token 延迟 / 流持续时长」计时逻辑。
//
// 所有流式 forward 方法此前都各自手写 firstTokenTime/firstTokenLatencyMs/streamDurationMs
// 三件套；streamTimer 把这段编排收进一个可复用单元，调用方只需 markFirstToken + finish。
type streamTimer struct {
	start          time.Time
	firstToken     time.Time
	firstLatencyMs int64
	durationMs     int64
}

// newStreamTimer 创建并启动计时器（以当前时刻为流起点）。
func newStreamTimer() *streamTimer {
	return &streamTimer{start: time.Now()}
}

// markFirstToken 在首个有效增量到达时记录首 token 延迟；重复调用幂等。
func (t *streamTimer) markFirstToken() {
	if t.firstToken.IsZero() {
		t.firstToken = time.Now()
		t.firstLatencyMs = t.firstToken.Sub(t.start).Milliseconds()
	}
}

// finish 流结束时结算首 token 之后的流持续时长。
func (t *streamTimer) finish() {
	if !t.firstToken.IsZero() {
		t.durationMs = time.Since(t.firstToken).Milliseconds()
	}
}

// tokenUsage 抽象不同上游协议的 token 用量来源。
//
// 一次模型调用收尾时需要做两件事：把 token 计数写进审计任务、把 input+output 总量
// 上报给限流器。三种协议（OpenAI Chat / Anthropic Message / Response API）各有自己的
// Usage 结构与提取规则，tokenUsage 把这种差异收敛到一个小接口背后。
type tokenUsage interface {
	apply(task *dto.ModelCallAuditTask)
	reportable() int64
}

type openAITokenUsage struct{ usage *dto.OpenAICompletionUsage }

func (u openAITokenUsage) apply(task *dto.ModelCallAuditTask) { task.SetTokensFromOpenAIUsage(u.usage) }

func (u openAITokenUsage) reportable() int64 {
	if u.usage == nil {
		return 0
	}
	return u.usage.InputOutputTokens()
}

type anthropicTokenUsage struct{ msg *dto.AnthropicMessage }

func (u anthropicTokenUsage) apply(task *dto.ModelCallAuditTask) {
	task.SetTokensFromAnthropicUsage(u.msg)
}

func (u anthropicTokenUsage) reportable() int64 {
	if u.msg == nil || u.msg.Usage == nil {
		return 0
	}
	return u.msg.Usage.InputOutputTokens()
}

type responseTokenUsage struct{ rsp *dto.OpenAICreateResponseRsp }

func (u responseTokenUsage) apply(task *dto.ModelCallAuditTask) {
	task.SetTokensFromResponseUsage(u.rsp)
}

func (u responseTokenUsage) reportable() int64 {
	if u.rsp == nil || u.rsp.Usage == nil {
		return 0
	}
	return u.rsp.Usage.InputOutputTokens()
}

type decisionTokenUsage struct{ rsp *dto.OpenAIDecisionRsp }

func (u decisionTokenUsage) apply(task *dto.ModelCallAuditTask) {
	task.SetTokensFromDecisionUsage(u.rsp)
}

func (u decisionTokenUsage) reportable() int64 {
	if u.rsp == nil || u.rsp.Usage == nil {
		return 0
	}
	return u.rsp.Usage.InputOutputTokens()
}

// callOutcome 描述一次模型调用收尾所需的全部信息——审计任务组装、token 上报、
// 上游状态/错误归一化的统一入参。
//
// successStatus=true 表示上游 HTTP 200 的非流式成功路径（状态码硬编码 200）；
// 否则由 ExtractUpstreamStatusAndError 从 err 推导状态码与错误信息。
// responseStatus 仅在 Response API native 路径下设置，用于注入 HTTP 200 但
// status=failed/incomplete 的 in-band 失败原因。
type callOutcome struct {
	model               *aggregate.Model
	endpoint            string
	upstreamProtocol    enum.ProtocolType
	apiProtocol         enum.ProtocolType
	firstTokenLatencyMs int64
	streamDurationMs    int64
	usage               tokenUsage
	successStatus       bool
	err                 error
	responseStatus      *dto.OpenAICreateResponseRsp
}

// recordModelCall 立即上报每次上游尝试的 token 用量，回退时只提交终局审计。
func recordModelCall(ctx context.Context, submitter TaskSubmitter, tokenMetrics TokenUsageRecorder, out callOutcome) {
	task := &dto.ModelCallAuditTask{
		Ctx:                 util.CopyContextValues(ctx),
		ModelID:             out.model.ModelID(),
		Endpoint:            out.endpoint,
		UpstreamProtocol:    out.upstreamProtocol,
		APIProtocol:         out.apiProtocol,
		FirstTokenLatencyMs: out.firstTokenLatencyMs,
		StreamDurationMs:    out.streamDurationMs,
		CreatedAt:           time.Now(),
	}

	if out.usage != nil {
		out.usage.apply(task)
		reportTokenUsage(ctx, out.usage.reportable())
		if tokenMetrics != nil {
			// InputTokens 已归一化为净输入，吞吐指标保持「总输入」口径：补回缓存两维
			tokenMetrics.AddInput(int64(task.InputTokens + task.CacheCreationInputTokens + task.CacheReadInputTokens))
			tokenMetrics.AddOutput(int64(task.OutputTokens))
		}
	}

	if out.err != nil {
		if deferral, ok := ctx.Value(constant.CtxKeyFailureAuditDeferral).(*failureAuditDeferral); ok && deferral.active {
			deferral.pending = func() { finishModelCall(ctx, submitter, task, out) }
			return
		}
	}
	finishModelCall(ctx, submitter, task, out)
}

func finishModelCall(ctx context.Context, submitter TaskSubmitter, task *dto.ModelCallAuditTask, out callOutcome) {
	if ticket, ok := ctx.Value(constant.CtxKeyAttemptTicket).(*attemptTicket); ok {
		task.Routing = ticket.routing.Snapshot()
	}
	if out.successStatus {
		task.UpstreamStatusCode = http.StatusOK
	} else {
		task.UpstreamStatusCode, task.ErrorMessage = extractUpstreamStatusAndError(out.err)
	}
	if out.responseStatus != nil {
		task.SetErrorFromResponseStatus(out.responseStatus)
	}

	PriceModelCall(task, out.model.Pricing())

	log := logger.WithCtx(ctx)
	outcome, level := constant.LogOutcomeSuccess, zap.InfoLevel
	var responseStatus string
	if out.responseStatus != nil {
		responseStatus = out.responseStatus.Status
	}
	if out.err != nil || task.UpstreamStatusCode >= http.StatusBadRequest || task.ErrorMessage != "" {
		outcome, level = constant.LogOutcomeFailed, zap.WarnLevel
		if errors.Is(out.err, io.ErrUnexpectedEOF) || (out.err == nil && responseStatus == enum.ResponseStatusIncomplete) {
			outcome = constant.LogOutcomeIncomplete
		}
	}
	fields := []zap.Field{
		zap.String("event", "llm.call.finished"),
		zap.String("outcome", outcome),
		zap.String("modelID", task.ModelID),
		zap.String("endpoint", task.Endpoint),
		zap.Uint("endpointAttempt", util.CtxValueUint(ctx, constant.CtxKeyEndpointAttempt)),
		zap.String("apiProtocol", task.APIProtocol),
		zap.String("upstreamProtocol", task.UpstreamProtocol),
		zap.String("providerResponseStatus", logger.Identifier(responseStatus)),
		zap.Int("auditStatusCode", task.UpstreamStatusCode),
		zap.Int64("firstTokenLatencyMs", task.FirstTokenLatencyMs),
		zap.Int64("streamDurationMs", task.StreamDurationMs),
		zap.Int("inputTokens", task.InputTokens),
		zap.Int("outputTokens", task.OutputTokens),
		zap.Int("cacheCreationInputTokens", task.CacheCreationInputTokens),
		zap.Int("cacheReadInputTokens", task.CacheReadInputTokens),
	}
	log.Log(level, "[LLMProxy] Model call finished", append(fields, logger.ErrorFields(out.err)...)...)
	if outcome == constant.LogOutcomeSuccess {
		commitAffinity(ctx, task)
	}

	// 审计是 best-effort：队列满/池已停会让任务丢失，至少留下一条可检索的告警日志
	if submitErr := submitter.SubmitModelCallAuditTask(task); submitErr != nil {
		fields := []zap.Field{
			zap.String("event", "llm.audit.dropped"),
			zap.String("endpoint", out.endpoint),
			zap.Int("auditStatusCode", task.UpstreamStatusCode),
		}
		log.Warn("[LLMProxy] Model call audit dropped", append(fields, logger.ErrorFields(submitErr)...)...)
	}
}

// PriceModelCall 按调用时刻与 prompt 总 token 匹配定价规则，计算估算费用并快照币种。
// 原生 Chat 断流但上游已提供用量时保留估算费用，不改变失败状态。
//
// 四维 token 互斥（上游 usage 已在 SetTokensFrom*Usage 归一化），
// prompt 总量 = 输入 + 缓存创建 + 缓存读取，即上游口径的输入总量；
// 输入维只计未命中缓存的净输入，避免缓存命中部分被输入价与缓存读价重复计费。
//
//   - task：审计任务（token 计数已就位）
//   - pricing：模型定价
func PriceModelCall(task *dto.ModelCallAuditTask, pricing vo.Pricing) {
	nativeChat := task.APIProtocol == enum.ProtocolOpenAIChatCompletion && task.UpstreamProtocol == enum.ProtocolOpenAIChatCompletion
	hasUsage := task.InputTokens+task.OutputTokens+task.CacheReadInputTokens+task.CacheCreationInputTokens > 0
	meteredDisconnect := nativeChat && hasUsage && task.UpstreamStatusCode == enum.CallStatusConnectionError
	if !pricing.IsPriced() || (task.UpstreamStatusCode != http.StatusOK && !meteredDisconnect) {
		return
	}
	at := task.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	promptTokens := int64(task.InputTokens) + int64(task.CacheCreationInputTokens) + int64(task.CacheReadInputTokens)
	rule := pricing.Match(at, promptTokens)
	price := priceTokenUsage(task, rule)
	total := price.Breakdown.Total()
	task.CostMicro = &total
	task.InputCostMicro = &price.Breakdown.InputMicro
	task.OutputCostMicro = &price.Breakdown.OutputMicro
	task.CacheCreateCostMicro = &price.Breakdown.CacheCreateMicro
	task.CacheReadCostMicro = &price.Breakdown.CacheReadMicro
	task.CacheCostStatus = string(price.Status)
	if price.Status == enum.CacheCostStatusComparable {
		task.UncachedInputCostMicro = &price.UncachedInputMicro
	}
	if task.CacheCreationInputTokens > 0 {
		task.CacheWriteLongCostMicro = &price.LongWriteMicro
	}
	task.PricingCurrency = string(pricing.Currency())
}

func priceTokenUsage(task *dto.ModelCallAuditTask, rule vo.PricingRule) vo.CachePrice {
	input, output := int64(task.InputTokens), int64(task.OutputTokens)
	write := vo.CacheWriteTiers{
		Total:      int64(task.CacheCreationInputTokens),
		TTLUnknown: task.CacheWriteTTLUnknown,
		Incomplete: task.CacheUsageIncomplete,
	}
	tier := enum.CacheLongTier1h
	if task.UpstreamProtocol == enum.ProtocolOpenAIResponse {
		tier = enum.CacheLongTier12h
		write.Long = int64(task.CacheCreation12hInputTokens)
	} else {
		write.Long = int64(task.CacheCreation1hInputTokens)
	}
	return rule.PriceWithCache(input, output, write, int64(task.CacheReadInputTokens), tier)
}

// commitAffinity 成功收尾时把对话亲和到本次回答的端点，价值与保持时长见 AffinityStay。
// fallback 换端点后成功的那次尝试会覆盖之前的记录。
func commitAffinity(ctx context.Context, task *dto.ModelCallAuditTask) {
	ticket, ok := ctx.Value(constant.CtxKeyAttemptTicket).(*attemptTicket)
	if !ok || ticket.route.feedback == nil || ticket.route.feedback.Affinity == nil || ticket.route.hint.Key == "" {
		return
	}
	worth, ttl := AffinityStay(task, ticket.endpoint)
	ticket.route.feedback.Affinity.Put(ctx, ticket.route.userID, ticket.route.alias, ticket.route.hint.Key,
		service.AffinityRecord{EndpointID: ticket.endpoint.AggregateID(), Worth: worth}, ttl)
}
