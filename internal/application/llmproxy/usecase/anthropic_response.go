package usecase

import (
	"cmp"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/converter"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	proxyutil "github.com/hcd233/aris-mass/internal/application/llmproxy/util"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
)

// forwardMessageViaResponse Anthropic Messages 客户端 → OpenAI Responses 上游（CompatRouteViaOpenAIResponse）。
//
// 请求按 Anthropic→Chat→Responses 组合转换；上游始终走 SSE，客户端非流式由
// consumer 聚合成 Anthropic Message。thinking 块不做等价映射，转换时丢弃。
func (u *anthropicUseCase) forwardMessageViaResponse(ctx context.Context, req *dto.AnthropicCreateMessageRequest, m *aggregate.Model, ep *aggregate.Endpoint) (port.Result, error) {
	exposedModel := req.Body.Model
	chatReq, convErr := (&converter.OpenAIProtocolConverter{}).FromAnthropicRequest(req.Body)
	if convErr != nil {
		logger.WithCtx(ctx).Error("[AnthropicUseCase] Failed to convert anthropic request to chat", logger.ErrorFields(convErr)...)
		return nil, proxyutil.SendAnthropicModelNotFoundError(exposedModel)
	}
	responseReq, convErr := (&converter.ResponseProtocolConverter{}).ToResponseRequest(chatReq)
	if convErr != nil {
		logger.WithCtx(ctx).Error("[AnthropicUseCase] Failed to convert chat request to response", logger.ErrorFields(convErr)...)
		return nil, proxyutil.SendAnthropicModelNotFoundError(exposedModel)
	}
	upstream, err := u.buildTransportEndpoint(ctx, m, ep, false)
	if err != nil {
		return nil, err
	}
	body := proxyutil.MarshalOpenAIResponseBodyForModel(responseReq, upstream.Model)

	startTime := time.Now()
	stream, err := u.openAIProxy.OpenCreateResponseStream(ctx, upstream, body)
	if err != nil {
		totalMs := time.Since(startTime).Milliseconds()
		recordModelCall(ctx, u.taskSubmitter, u.tokenMetrics, callOutcome{
			model:               m,
			endpoint:            ep.Name(),
			upstreamProtocol:    enum.ProtocolOpenAIResponse,
			apiProtocol:         enum.ProtocolAnthropicMessage,
			firstTokenLatencyMs: totalMs,
			err:                 err,
		})
		return nil, ProxyErrorFromUpstream(err, enum.ProtocolKindAnthropic, anthropicInternalErrorBody)
	}

	consumer := &anthropicViaResponseConsumer{
		u:            u,
		ctx:          ctx,
		req:          req,
		m:            m,
		endpoint:     ep.Name(),
		exposedModel: exposedModel,
		stream:       stream,
		timer:        newStreamTimer(),
		chatConv:     &converter.OpenAIProtocolConverter{},
		responseConv: converter.NewResponseToChatStreamConverter(exposedModel),
		tracker:      converter.NewSSEContentBlockTracker(),
		agg:          proxyutil.NewChatCompletionStreamAggregator(),
		isFirst:      true,
	}
	if lo.FromPtr(req.Body.Stream) {
		return &port.StreamResult{
			Protocol: enum.ProtocolKindAnthropic,
			Open: func() (port.Stream, error) {
				return &anthropicMessageViaResponseStream{consumer}, nil
			},
		}, nil
	}
	return consumer.unary(ctx)
}

// anthropicViaResponseConsumer 消费 Responses 上游 SSE：事件→Chat chunk→Anthropic 事件/聚合。
type anthropicViaResponseConsumer struct {
	u            *anthropicUseCase
	ctx          context.Context
	req          *dto.AnthropicCreateMessageRequest
	m            *aggregate.Model
	endpoint     string
	exposedModel string
	stream       io.ReadCloser
	timer        *streamTimer
	chatConv     *converter.OpenAIProtocolConverter
	responseConv *converter.ResponseToChatStreamConverter
	tracker      *converter.SSEContentBlockTracker
	agg          *proxyutil.ChatCompletionStreamAggregator
	isFirst      bool
}

func (s *anthropicViaResponseConsumer) consume(ctx context.Context, onEvent func(dto.AnthropicSSEEvent) error) error {
	err := s.u.openAIProxy.ReadCreateResponseStream(ctx, s.stream, func(event string, data []byte) error {
		if proxyutil.IsResponseAPIDeltaEvent(event) {
			s.timer.markFirstToken()
		}
		chunks, convErr := s.responseConv.HandleEvent(event, data)
		if convErr != nil {
			return convErr
		}
		if rsp := s.responseConv.FinalResponse(); rsp != nil && rsp.Status == enum.ResponseStatusFailed {
			return responseFailedUpstreamError(rsp)
		}
		for _, chunk := range chunks {
			s.agg.Add(chunk)
			if onEvent == nil {
				continue
			}
			events, convErr := s.chatConv.ToAnthropicSSEResponse(chunk, s.isFirst, s.exposedModel, s.tracker)
			s.isFirst = false
			if convErr != nil {
				return convErr
			}
			for _, anthropicEvent := range events {
				if writeErr := onEvent(anthropicEvent); writeErr != nil {
					return writeErr
				}
			}
		}
		return nil
	})
	s.timer.finish()
	if err != nil {
		return err
	}
	if s.responseConv.FinalResponse() == nil {
		return &model.UpstreamConnectionError{Cause: cmp.Or(ctx.Err(), io.ErrUnexpectedEOF)}
	}
	return nil
}

func (s *anthropicViaResponseConsumer) message() *dto.AnthropicMessage {
	completion := s.agg.Completion()
	if completion == nil {
		return nil
	}
	msg, err := s.chatConv.ToAnthropicResponse(completion)
	if err != nil {
		return nil
	}
	msg.Model = s.exposedModel
	return msg
}

// unary 聚合上游 SSE 为完整 Anthropic Message（客户端非流式）。
func (s *anthropicViaResponseConsumer) unary(ctx context.Context) (port.Result, error) {
	if err := s.consume(ctx, nil); err != nil {
		s.record(nil, err, false)
		return nil, ProxyErrorFromUpstream(err, enum.ProtocolKindAnthropic, anthropicInternalErrorBody)
	}
	anthropicMsg := s.message()
	if anthropicMsg == nil {
		err := &model.UpstreamConnectionError{Cause: io.ErrUnexpectedEOF}
		s.record(nil, err, false)
		return nil, ProxyErrorFromUpstream(err, enum.ProtocolKindAnthropic, anthropicInternalErrorBody)
	}
	bodyBytes := lo.Must1(sonic.Marshal(anthropicMsg))
	s.record(anthropicMsg, nil, true)

	headers := buildPassthroughHeaders(ctx)
	headers[constant.HTTPHeaderContentType] = constant.HTTPContentTypeJSON
	return &port.JSONResult{
		StatusCode: http.StatusOK,
		Headers:    headers,
		Body:       bodyBytes,
		Protocol:   enum.ProtocolKindAnthropic,
	}, nil
}

func (s *anthropicViaResponseConsumer) record(msg *dto.AnthropicMessage, err error, successStatus bool) {
	s.u.storeAnthropicFromMsg(s.ctx, s.req, msg, err, s.m.ModelID())
	recordModelCall(s.ctx, s.u.taskSubmitter, s.u.tokenMetrics, callOutcome{
		model:               s.m,
		endpoint:            s.endpoint,
		upstreamProtocol:    enum.ProtocolOpenAIResponse,
		apiProtocol:         enum.ProtocolAnthropicMessage,
		firstTokenLatencyMs: s.timer.firstLatencyMs,
		streamDurationMs:    s.timer.durationMs,
		usage:               responseTokenUsage{s.responseConv.FinalResponse()},
		successStatus:       successStatus,
		err:                 err,
		responseStatus:      s.responseConv.FinalResponse(),
	})
}

// anthropicMessageViaResponseStream 实现 port.Stream，把 Responses SSE 转成 Anthropic 事件。
type anthropicMessageViaResponseStream struct {
	*anthropicViaResponseConsumer
}

func (s *anthropicMessageViaResponseStream) Read(ctx context.Context, sink port.EventSink) error {
	err := s.consume(ctx, func(event dto.AnthropicSSEEvent) error {
		return sink.WriteEvent(event.Event, event.Data)
	})
	if err != nil {
		proxyutil.WriteUpstreamSSEError(ctx, sink, err, enum.ProtocolKindAnthropic)
	} else {
		_ = proxyutil.WriteAnthropicMessageStop(sink) //nolint:errcheck // best-effort write
	}
	s.record(s.message(), err, false)
	return err
}

func (s *anthropicMessageViaResponseStream) Close() error {
	return s.stream.Close()
}
