package usecase

import (
	"context"
	"fmt"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	proxyutil "github.com/hcd233/aris-mass/internal/application/llmproxy/util"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

var anthropicInternalErrorBody = lo.Must1(sonic.Marshal(&dto.AnthropicErrorResponse{
	Type:  constant.AnthropicInternalErrorBodyType,
	Error: &dto.AnthropicError{Type: constant.AnthropicInternalErrorType, Message: constant.AnthropicInternalErrorMessage},
}))

type anthropicUseCase struct {
	resolver         service.EndpointResolver
	modelsQuery      ListAnthropicModels
	countTokensQuery CountTokens
	anthropicProxy   AnthropicProxyPort
	openAIProxy      OpenAIProxyPort
	taskSubmitter    TaskSubmitter
	triggerChecker   TriggerChecker
	tokenMetrics     TokenUsageRecorder
	feedback         *SchedulingFeedback
	tokenProvider    service.OAuthTokenProvider
}

func NewAnthropicUseCase(
	resolver service.EndpointResolver,
	modelsQuery ListAnthropicModels,
	countTokensQuery CountTokens,
	anthropicProxy AnthropicProxyPort,
	openAIProxy OpenAIProxyPort,
	taskSubmitter TaskSubmitter,
	triggerChecker TriggerChecker,
	tokenMetrics TokenUsageRecorder,
	feedback *SchedulingFeedback,
	tokenProvider service.OAuthTokenProvider,
) port.AnthropicUseCase {
	return &anthropicUseCase{
		resolver:         resolver,
		modelsQuery:      modelsQuery,
		countTokensQuery: countTokensQuery,
		anthropicProxy:   anthropicProxy,
		openAIProxy:      openAIProxy,
		taskSubmitter:    taskSubmitter,
		triggerChecker:   triggerChecker,
		tokenMetrics:     tokenMetrics,
		feedback:         feedback,
		tokenProvider:    tokenProvider,
	}
}

// buildTransportEndpoint 组装传输层端点（OAuth 端点在此注入 access token 与稳定身份）。
func (u *anthropicUseCase) buildTransportEndpoint(ctx context.Context, m *aggregate.Model, ep *aggregate.Endpoint, isAnthropic bool) (vo.UpstreamEndpoint, error) {
	return buildTransportEndpointWithToken(ctx, m, ep, isAnthropic, u.tokenProvider)
}

func (u *anthropicUseCase) ListModels(ctx context.Context) (*dto.AnthropicListModelsRsp, error) {
	return u.modelsQuery.Handle(ctx)
}

func (u *anthropicUseCase) CountTokens(ctx context.Context, req *dto.AnthropicCountTokensRequest) (*dto.AnthropicTokensCount, error) {
	return u.countTokensQuery.Handle(ctx, req)
}

func (u *anthropicUseCase) CreateMessage(ctx context.Context, req *dto.AnthropicCreateMessageRequest) (port.Result, error) {
	log := logger.WithCtx(ctx)

	var compatRoute enum.CompatRoute
	userID := util.CtxValueUint(ctx, constant.CtxKeyUserID)
	affKey, _ := AffinityKey(ctx, req.Body.Model, firstUserTextAnthropic(req.Body.Messages))
	hint := service.AffinityHint{Key: affKey, WithinTurn: IsToolTurnAnthropic(req.Body.Messages)}
	cands, outcome, err := u.resolver.ResolveCandidatesWithAffinity(ctx, userID, vo.EndpointAlias(req.Body.Model), hint, func(ep *aggregate.Endpoint) bool {
		return SelectCompatRoute(enum.ProxyAPIAnthropicMessage, ep) != enum.CompatRouteUnsupported
	})
	if err != nil {
		log.Error("[AnthropicUseCase] Messages model resolve failed", append(logger.ErrorFields(err), zap.String("model", req.Body.Model))...)
		return nil, proxyutil.ModelResolveError(err, enum.ProtocolKindAnthropic, req.Body.Model)
	}
	ep, m := cands[0].Endpoint, cands[0].Model
	compatRoute = SelectCompatRoute(enum.ProxyAPIAnthropicMessage, ep)

	if matched := u.checkContent(req); len(matched) > 0 {
		_ = u.triggerChecker.IncrementHits(ctx, matched) //nolint:errcheck // best-effort hit counting

		if denyIDs := u.triggerChecker.DenyIDs(matched); len(denyIDs) > 0 {
			upstreamProtocol := anthropicRouteUpstreamProtocol(compatRoute)
			words := u.triggerChecker.MatchedWords(denyIDs)
			auditTask := &dto.ModelCallAuditTask{
				Ctx:              util.CopyContextValues(ctx),
				ModelID:          m.ModelID(),
				Endpoint:         ep.Name(),
				UpstreamProtocol: upstreamProtocol,
				APIProtocol:      enum.ProtocolAnthropicMessage,
				ErrorMessage:     fmt.Sprintf(constant.TriggerAuditRemarkTemplate, formatTriggerWords(words)),
			}
			_ = u.taskSubmitter.SubmitModelCallAuditTask(auditTask) //nolint:errcheck // best-effort audit
			// 内容拦截：返回协议原生 refusal 消息（200），替代 403
			return proxyutil.BuildAnthropicContentFilter(req.Body.Model, req.Body.Stream != nil && *req.Body.Stream), nil
		}

		if result := u.interceptAnthropicCapture(ctx, req, m, ep, anthropicRouteUpstreamProtocol(compatRoute), matched, req.Body.Stream != nil && *req.Body.Stream); result != nil {
			return result, nil
		}

		// 同时命中 omit 与 capture 词（capture 词未落在最后一条用户提问中、未短路）时：旁路保存上下文。
		if hit := u.omitAndCaptureMessageHit(matched, req); hit != nil {
			submitCaptureAudit(ctx, u.taskSubmitter, m, ep.Name(), anthropicRouteUpstreamProtocol(compatRoute), enum.ProtocolAnthropicMessage, hit.words)
			u.storeAnthropicHistory(ctx, req, m, hit.lastIdx)
		}

		if len(u.triggerChecker.OmitIDs(matched)) > 0 {
			ctx = context.WithValue(ctx, constant.CtxKeySkipStore, true)
		}
	}

	rc := routeContext{
		feedback: u.feedback, userID: userID, alias: req.Body.Model, hint: hint, outcome: outcome,
		api: enum.ProxyAPIAnthropicMessage, submitter: u.taskSubmitter,
	}
	return runWithFallback(ctx, constant.ModuleAnthropicUseCase, rc, cands, func(actx context.Context, cand service.Candidate) (port.Result, error) {
		return u.dispatchMessage(actx, req, cand.Model, cand.Endpoint)
	})
}

// dispatchMessage 按候选端点的兼容路由分发 messages 转发（单端点单次尝试）。
func (u *anthropicUseCase) dispatchMessage(ctx context.Context, req *dto.AnthropicCreateMessageRequest, m *aggregate.Model, ep *aggregate.Endpoint) (port.Result, error) {
	exposedModel := req.Body.Model
	switch SelectCompatRoute(enum.ProxyAPIAnthropicMessage, ep) {
	case enum.CompatRouteNative:
		stream := req.Body.Stream != nil && *req.Body.Stream
		upstream, err := u.buildTransportEndpoint(ctx, m, ep, true)
		if err != nil {
			return nil, err
		}
		return u.forwardMessageNative(ctx, req, m, ep, upstream, exposedModel, stream)
	case enum.CompatRouteViaOpenAIChat:
		return u.forwardMessageViaChat(ctx, req, m, ep, exposedModel)
	case enum.CompatRouteViaOpenAIResponse:
		return u.forwardMessageViaResponse(ctx, req, m, ep)
	default:
		return nil, proxyutil.SendAnthropicModelNotFoundError(req.Body.Model)
	}
}
