package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
)

// routingTracker 汇总一次请求的重试与端点切换，并按端点 ID 分配请求内稳定序号。
type routingTracker struct {
	history   *model.RoutingHistory
	seqByID   map[uint]int
	nextSeqNo int
}

func newRoutingTracker() *routingTracker {
	return &routingTracker{history: &model.RoutingHistory{}, seqByID: map[uint]int{}}
}

// endpointSeq 返回端点在本请求内的固定序号，首次出现时按出现顺序递增分配。
func (t *routingTracker) endpointSeq(endpointID uint) int {
	if seq, ok := t.seqByID[endpointID]; ok {
		return seq
	}
	t.nextSeqNo++
	t.seqByID[endpointID] = t.nextSeqNo
	return t.nextSeqNo
}

func newRoutingEvent(endpoint string, seq int, err error, elapsed time.Duration) model.RoutingEvent {
	event := model.RoutingEvent{Endpoint: endpoint, EndpointSeq: seq, DurationMs: elapsed.Milliseconds()}
	var upstream *model.UpstreamError
	var connection *model.UpstreamConnectionError
	var circuit *model.CircuitOpenError
	var busy *model.BulkheadFullError
	var oauth *model.OAuthCredentialError
	switch {
	case errors.As(err, &upstream):
		event.Reason = enum.RoutingFailureHTTP
		event.StatusCode = upstream.StatusCode
	case errors.As(err, &connection):
		event.Reason = enum.RoutingFailureConnection
	case errors.As(err, &circuit):
		event.Reason = enum.RoutingFailureCircuit
	case errors.As(err, &busy):
		event.Reason = enum.RoutingFailureBusy
	case errors.As(err, &oauth):
		event.Reason = enum.RoutingFailureOAuth
	default:
		event.Reason = enum.RoutingFailureOther
	}
	return event
}

// recordRouteFailure 补齐在准备端点或转换阶段终止的调用，保留此前发生的路由事件。
func recordRouteFailure(ctx context.Context, rc routeContext, candidate service.Candidate, err error, elapsed time.Duration) {
	route := SelectCompatRoute(rc.api, candidate.Endpoint)
	inbound, upstream := auditProtocols(rc.api, route)
	failure := newRoutingEvent(candidate.Endpoint.Name(), 0, err, elapsed)
	recordModelCall(ctx, rc.submitter, nil, callOutcome{
		model:               candidate.Model,
		endpoint:            failure.Endpoint,
		apiProtocol:         inbound,
		upstreamProtocol:    upstream,
		firstTokenLatencyMs: failure.DurationMs,
		err:                 ierr.New(ierr.ErrProxyRequest, string(failure.Reason)),
	})
}

func auditProtocols(api enum.ProxyAPI, route enum.CompatRoute) (inbound, upstream enum.ProtocolType) {
	switch api {
	case enum.ProxyAPIOpenAIResponse:
		return enum.ProtocolOpenAIResponse, openAIResponseRouteUpstreamProtocol(route)
	case enum.ProxyAPIAnthropicMessage:
		return enum.ProtocolAnthropicMessage, anthropicRouteUpstreamProtocol(route)
	case enum.ProxyAPIOpenAIDecision:
		return enum.ProtocolOpenAIDecision, enum.ProtocolOpenAIDecision
	default:
		return enum.ProtocolOpenAIChatCompletion, openAIChatRouteUpstreamProtocol(route)
	}
}
