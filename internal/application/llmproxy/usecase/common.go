package usecase

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/oauthquota"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/common/ratelimit"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/logger"
)

// failureAuditDeferral 单次 fallback 尝试的失败审计暂存槽。
//
// active 仅在 attempt 执行期间为 true：流建立后（runWithFallback 已返回）
// 发生的失败审计直接提交，不会被吞掉。
type failureAuditDeferral struct {
	active  bool
	pending func()
}

// ProxyErrorFromUpstream 透传"打开上游流"阶段的错误：将 *model.UpstreamError 转换为
// *port.ProxyError，保证上游状态码/响应头/错误体原样下发，而不是包进 200 的 SSE 流。
// 熔断打开（*model.CircuitOpenError）与信号量满载（*model.BulkheadFullError）映射为
// 503 + Retry-After 的降级响应。
// 仅适用于流式请求在流开始前即失败的场景；流开始后的中断仍走 WriteUpstreamSSEError。
//
//   - err：上游/容错错误
//   - protocol：入口协议（决定错误体格式）
//   - fallbackBody：未知错误的兜底错误体
func ProxyErrorFromUpstream(err error, protocol enum.ProtocolKind, fallbackBody []byte) *port.ProxyError {
	var upstreamErr *model.UpstreamError
	if errors.As(err, &upstreamErr) {
		headers := upstreamErr.Headers
		if headers == nil {
			headers = map[string]string{}
		}
		headers[constant.HTTPHeaderContentType] = constant.HTTPContentTypeJSON
		return &port.ProxyError{
			StatusCode: upstreamErr.StatusCode,
			Headers:    headers,
			Body:       []byte(upstreamErr.Body),
			Cause:      err,
			Protocol:   protocol,
		}
	}

	var circuitErr *model.CircuitOpenError
	if errors.As(err, &circuitErr) {
		retryAfter := int(math.Ceil(circuitErr.RetryAfter.Seconds()))
		return guardRejectedProxyError(circuitErr, protocol, guardOpenFallbackBody(protocol), retryAfter)
	}
	var bulkheadErr *model.BulkheadFullError
	if errors.As(err, &bulkheadErr) {
		return guardRejectedProxyError(bulkheadErr, protocol, guardFullFallbackBody(protocol), constant.BulkheadRetryAfterSeconds)
	}

	return &port.ProxyError{
		StatusCode: http.StatusBadGateway,
		Headers:    map[string]string{constant.HTTPHeaderContentType: constant.HTTPContentTypeJSON},
		Body:       fallbackBody,
		Cause:      err,
		Protocol:   protocol,
	}
}

// guardRejectedProxyError 把熔断/满载错误映射为 503 + Retry-After 的降级响应。
func guardRejectedProxyError(cause error, protocol enum.ProtocolKind, body []byte, retryAfter int) *port.ProxyError {
	if retryAfter < 1 {
		retryAfter = 1
	}
	return &port.ProxyError{
		StatusCode: http.StatusServiceUnavailable,
		Headers: map[string]string{
			constant.HTTPHeaderContentType: constant.HTTPContentTypeJSON,
			constant.HTTPHeaderRetryAfter:  strconv.Itoa(retryAfter),
		},
		Body:     body,
		Cause:    cause,
		Protocol: protocol,
	}
}

// guardOpenFallbackBody 熔断打开的降级错误体（按协议格式；type 用官方枚举，不暴露内部实现语义）。
func guardOpenFallbackBody(protocol enum.ProtocolKind) []byte {
	if protocol == enum.ProtocolKindAnthropic {
		return []byte(`{"type":"error","error":{"type":"overloaded_error","message":"上游服务暂时不可用，请稍后重试或更换模型"}}`)
	}
	return []byte(`{"error":{"message":"上游服务暂时不可用，请稍后重试或更换模型","type":"server_error","code":"circuit_open"}}`)
}

// guardFullFallbackBody 信号量满载的降级错误体（按协议格式；type 用官方枚举，不暴露内部实现语义）。
func guardFullFallbackBody(protocol enum.ProtocolKind) []byte {
	if protocol == enum.ProtocolKindAnthropic {
		return []byte(`{"type":"error","error":{"type":"overloaded_error","message":"上游负载过高，请稍后重试"}}`)
	}
	return []byte(`{"error":{"message":"上游负载过高，请稍后重试","type":"server_error","code":"bulkhead_full"}}`)
}

// extractUpstreamStatusAndError 从 err 提取上游状态码与错误信息，用于审计任务。
// 与 transport 层的同名工具等价，但在 application 层内定义以避免反向依赖 HTTP 边界。
func extractUpstreamStatusAndError(err error) (statusCode int, errorMessage string) {
	if err == nil {
		return http.StatusOK, ""
	}
	var ue *model.UpstreamError
	if errors.As(err, &ue) {
		msg := ue.Error()
		if ue.Body != "" {
			msg += fmt.Sprintf(constant.ColonMessageTemplate, ue.Body)
		}
		return ue.StatusCode, msg
	}
	var connErr *model.UpstreamConnectionError
	if errors.As(err, &connErr) {
		return enum.CallStatusConnectionError, connErr.Error()
	}
	return enum.CallStatusUnknownError, err.Error()
}

// reportTokenUsage 从 context 取出 TokenUsageReporter 并上报实际 token 用量。
func reportTokenUsage(ctx context.Context, tokens int64) {
	if tokens <= 0 {
		return
	}
	reporter, ok := ctx.Value(constant.CtxKeyTokenUsageReporter).(ratelimit.TokenUsageReporter)
	if !ok || reporter == nil {
		return
	}
	reporter.Report(ctx, tokens)
}

// CanSwitchEndpoint 判断转发失败是否可切换到下一个候选端点。
//
// 可切换：连接错误 / 5xx / 429（common/model 的 Retryable()，与 transport 层
// IsRetryableError 共用一份判定），以及 Guard 熔断打开、信号量满载
// （端点熔断正是换端点的时机）。errors.As 穿透 ProxyError.Cause 后判定。
func CanSwitchEndpoint(err error) bool {
	if err == nil {
		return false
	}
	var connErr *model.UpstreamConnectionError
	if errors.As(err, &connErr) {
		return connErr.Retryable()
	}
	var upstreamErr *model.UpstreamError
	if errors.As(err, &upstreamErr) {
		// 404 model_not_found 是端点/模型级问题，其他端点可能有该模型，允许切换；
		// 普通 404（地址错误等）仍按客户端错误处理。
		return upstreamErr.Retryable() || service.IsModelNotFound(upstreamErr.StatusCode, []byte(upstreamErr.Body))
	}
	var circuitErr *model.CircuitOpenError
	if errors.As(err, &circuitErr) {
		return true
	}
	var bulkheadErr *model.BulkheadFullError
	if errors.As(err, &bulkheadErr) {
		return true
	}
	var oauthErr *model.OAuthCredentialError
	if errors.As(err, &oauthErr) {
		return true
	}
	var proxyErr *port.ProxyError
	if errors.As(err, &proxyErr) {
		if proxyErr.Cause != nil {
			return CanSwitchEndpoint(proxyErr.Cause)
		}
		return service.IsModelNotFound(proxyErr.StatusCode, proxyErr.Body)
	}
	return false
}

// buildTransportEndpointWithToken 为消息转发和 token 计数组装传输层端点。
// OAuth 端点按需刷新 access token，并携带同一稳定身份 StableKey 与端点 ID（在途计数归属）。
func buildTransportEndpointWithToken(ctx context.Context, m *aggregate.Model, ep *aggregate.Endpoint, isAnthropic bool, tokens service.OAuthTokenProvider) (vo.UpstreamEndpoint, error) {
	baseURL := ep.OpenaiBaseURL()
	if isAnthropic {
		baseURL = ep.AnthropicBaseURL()
	}
	authType := ep.AuthType()
	if !authType.IsOAuth() {
		upstream := vo.NewUpstreamEndpointFromCredential(m.UpstreamModel(), ep.APIKey(), baseURL, authType, "", "")
		upstream.EndpointID = ep.AggregateID()
		return upstream, nil
	}
	if tokens == nil {
		return vo.UpstreamEndpoint{}, ierr.New(ierr.ErrInternal, "oauth token provider is not wired")
	}
	access, err := tokens.GetAccessToken(ctx, ep.AggregateID())
	if err != nil {
		return vo.UpstreamEndpoint{}, err
	}
	stableKey := fmt.Sprintf(constant.OAuthEndpointStableKeyTemplate, ep.AggregateID())
	upstream := vo.NewUpstreamEndpointFromCredential(m.UpstreamModel(), access.Token, baseURL, authType, access.AccountRef, stableKey)
	upstream.EndpointID = ep.AggregateID()
	return upstream, nil
}

// SchedulingFeedback 汇集转发尝试的写侧依赖，不参与候选查询；测试或无订阅场景可为 nil。
type SchedulingFeedback struct {
	Affinity interface {
		Put(context.Context, uint, string, string, service.AffinityRecord, time.Duration)
	}
	Sink  interface{ Mark(context.Context, uint) }
	Quota service.QuotaRecorder
	// Health 模型不可用证据写入（404）；nil 表示不启用。
	Health service.ModelHealth
}

// routeContext 一次请求的路由上下文：亲和输入与判定结果、亲和存储、调度反馈入口。
type routeContext struct {
	feedback  *SchedulingFeedback
	userID    uint
	alias     string
	hint      service.AffinityHint
	outcome   enum.AffinityOutcome
	api       enum.ProxyAPI
	submitter TaskSubmitter
}

// attemptTicket 绑定本次尝试的上游端点，收头时交付额度，成功收尾时提交亲和。
// 经 ctx（CtxKeyAttemptTicket）传递，8 条转发路径共用 recordModelCall 这一个收口。
type attemptTicket struct {
	route    routeContext
	endpoint *aggregate.Endpoint
	routing  *model.RoutingHistory
}

// ObserveQuotaHeaders 仅处理当前尝试的订阅端点，永不从跨尝试共享的透传头回推额度。
func (t *attemptTicket) ObserveQuotaHeaders(ctx context.Context, headers http.Header, observedAt time.Time) {
	feedback := t.route.feedback
	if feedback == nil || feedback.Quota == nil || !t.endpoint.AuthType().IsOAuth() {
		return
	}
	windows := oauthquota.ParseQuotaHeaders(t.endpoint.AuthType(), headers, observedAt)
	if len(windows) > 0 {
		feedback.Quota.Record(ctx, t.endpoint.AggregateID(), windows, observedAt)
	}
}

// runWithFallback 按候选顺序转发，失败且 CanSwitchEndpoint 时切换到下一个端点。
//
// dispatch 内部仍走 transport 层同端点重试（SendUpstreamWithRetry）与 Guard 熔断租约；
// 仅在流建立前的失败可切换——流一旦交付给 handler 即为终局。
// 候选耗尽、不可切换或请求已取消（客户端断开/服务 drain）时返回最后一次错误。
// 每次尝试注入收尾票据（attemptTicket）；订阅端点被上游 429 时回写沉底。
//
// 终局提交一条审计，记录实际发生的重试和端点切换。
func runWithFallback(ctx context.Context, module string, rc routeContext, cands []service.Candidate, attempt func(context.Context, service.Candidate) (port.Result, error)) (port.Result, error) {
	log := logger.WithCtx(ctx)
	tracker := newRoutingTracker()
	var lastErr error
	for i := range cands {
		candidate := cands[i]
		endpoint := candidate.Endpoint.Name()
		seq := tracker.endpointSeq(candidate.Endpoint.AggregateID())
		deferral := &failureAuditDeferral{active: true}
		attemptCtx := context.WithValue(ctx, constant.CtxKeyFailureAuditDeferral, deferral)
		attemptCtx = context.WithValue(attemptCtx, constant.CtxKeyEndpointAttempt, uint(i+1))
		attemptCtx = context.WithValue(attemptCtx, constant.CtxKeyAttemptTicket,
			&attemptTicket{route: rc, endpoint: candidate.Endpoint, routing: tracker.history})
		attemptCtx = context.WithValue(attemptCtx, constant.CtxKeyUpstreamRetryObserver,
			func(err error, elapsed, backoff time.Duration) {
				event := newRoutingEvent(endpoint, seq, err, elapsed)
				event.Action = enum.RoutingActionRetry
				event.BackoffMs = backoff.Milliseconds()
				tracker.history.Add(event)
			})
		log.Info("["+module+"] Trying endpoint", append([]zap.Field{
			zap.String("event", "llm.route.attempt"),
			zap.String("model", logger.Identifier(rc.alias)),
			zap.Uint("endpointID", candidate.Endpoint.AggregateID()),
			zap.String("endpoint", candidate.Endpoint.Name()),
			zap.String("upstreamModel", logger.Identifier(candidate.Model.UpstreamModel())),
			zap.Int("endpointAttempt", i+1),
			zap.Int("candidateCount", len(cands)),
			zap.String("affinity", rc.outcome),
		}, schedFields(candidate)...)...)
		started := time.Now()
		result, fwdErr := attempt(attemptCtx, candidate)
		deferral.active = false
		if fwdErr == nil {
			clearModelHealth(ctx, rc.feedback, candidate)
			return result, nil
		}
		elapsed := time.Since(started)
		lastErr = fwdErr
		markModelHealth(ctx, rc.feedback, candidate, fwdErr)
		if rc.feedback != nil && rc.feedback.Sink != nil && candidate.Endpoint.AuthType().IsOAuth() && isRateLimited(fwdErr) {
			rc.feedback.Sink.Mark(ctx, candidate.Endpoint.AggregateID())
		}
		if i == len(cands)-1 || ctx.Err() != nil || !CanSwitchEndpoint(fwdErr) {
			fields := []zap.Field{
				zap.String("event", "llm.route.failed"),
				zap.Uint("endpointID", candidate.Endpoint.AggregateID()),
				zap.Int("endpointAttempt", i+1),
			}
			log.Warn("["+module+"] Endpoint attempts ended in failure", append(fields, logger.ErrorFields(fwdErr)...)...)
			if deferral.pending != nil {
				deferral.pending()
			} else if len(tracker.history.Events) > 0 {
				recordRouteFailure(attemptCtx, rc, candidate, fwdErr, elapsed)
			}
			return nil, fwdErr
		}
		next := cands[i+1]
		event := newRoutingEvent(endpoint, seq, fwdErr, elapsed)
		event.Action = enum.RoutingActionFallback
		event.NextEndpoint = next.Endpoint.Name()
		event.NextEndpointSeq = tracker.endpointSeq(next.Endpoint.AggregateID())
		tracker.history.Add(event)
		fields := []zap.Field{
			zap.String("event", "llm.route.fallback"),
			zap.String("model", logger.Identifier(rc.alias)),
			zap.String("endpoint", candidate.Endpoint.Name()),
			zap.Uint("endpointID", candidate.Endpoint.AggregateID()),
			zap.Int("endpointAttempt", i+1),
			zap.String("nextEndpoint", cands[i+1].Endpoint.Name()),
			zap.Uint("nextEndpointID", cands[i+1].Endpoint.AggregateID()),
		}
		log.Warn("["+module+"] Upstream failed, switching endpoint", append(fields, logger.ErrorFields(fwdErr)...)...)
	}
	return nil, lastErr
}

// clearModelHealth 任意一次成功尝试后清除该 (端点, 上游模型) 的 404 证据。
func clearModelHealth(ctx context.Context, feedback *SchedulingFeedback, candidate service.Candidate) {
	if feedback == nil || feedback.Health == nil {
		return
	}
	feedback.Health.Clear(ctx, candidate.Endpoint.AggregateID(), candidate.Model.UpstreamModel())
}

// markModelHealth 上游明确返回模型不存在时写入短期证据；其他错误（连接/5xx/429）不标记。
func markModelHealth(ctx context.Context, feedback *SchedulingFeedback, candidate service.Candidate, err error) {
	if feedback == nil || feedback.Health == nil || !isModelMissingError(err) {
		return
	}
	feedback.Health.Mark(ctx, candidate.Endpoint.AggregateID(), candidate.Model.UpstreamModel())
}

func isModelMissingError(err error) bool {
	var proxyErr *port.ProxyError
	if errors.As(err, &proxyErr) {
		return service.IsModelNotFound(proxyErr.StatusCode, proxyErr.Body)
	}
	var upstreamErr *model.UpstreamError
	if errors.As(err, &upstreamErr) {
		return service.IsModelNotFound(upstreamErr.StatusCode, []byte(upstreamErr.Body))
	}
	return false
}

// schedFields 订阅候选的调度快照日志字段；api_key 候选不输出。
func schedFields(c service.Candidate) []zap.Field {
	if !c.Endpoint.AuthType().IsOAuth() {
		return nil
	}
	return []zap.Field{
		zap.Bool("quotaKnown", c.Sched.Quota.Known),
		zap.Float64("quotaUsed", c.Sched.Quota.Used),
		zap.Bool("sunk", c.Sched.Sunk()),
		zap.Int("inFlight", c.Sched.InFlight),
	}
}

// isRateLimited 错误是否为上游 429（穿透 ProxyError 包装）。
func isRateLimited(err error) bool {
	var upstreamErr *model.UpstreamError
	return errors.As(err, &upstreamErr) && upstreamErr.StatusCode == http.StatusTooManyRequests
}
