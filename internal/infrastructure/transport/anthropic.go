package transport

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/bytedance/sonic"

	proxyutil "github.com/hcd233/aris-mass/internal/application/llmproxy/util"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"

	usecase "github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
)

type anthropicProxy struct {
	tracker *inflight.Tracker
	guard   *EndpointGuard
}

var _ usecase.AnthropicProxyPort = (*anthropicProxy)(nil)

func NewAnthropicProxy(tracker *inflight.Tracker, guard *EndpointGuard) usecase.AnthropicProxyPort {
	return &anthropicProxy{tracker: tracker, guard: guard}
}

func (p *anthropicProxy) ForwardCreateMessage(ctx context.Context, ep vo.UpstreamEndpoint, body []byte) (*dto.AnthropicMessage, error) {
	log := logger.WithCtx(ctx)

	resp, err := p.sendRequest(ctx, ep, constant.UpstreamPathAnthropicMessages, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // ensure body closed on return

	respBody, err := readLimitedUpstreamBody(resp.Body)
	if err != nil {
		log.Error("[AnthropicProxy] Read upstream response error", logger.ErrorFields(err)...)
		return nil, &model.UpstreamConnectionError{Cause: err}
	}

	message := &dto.AnthropicMessage{}
	if err := sonic.Unmarshal(respBody, message); err != nil {
		log.Warn("[AnthropicProxy] Unmarshal upstream response error", logger.ErrorFields(err)...)
		return nil, &model.UpstreamConnectionError{Cause: err}
	}

	return message, nil
}

func (p *anthropicProxy) OpenCreateMessageStream(ctx context.Context, ep vo.UpstreamEndpoint, body []byte) (io.ReadCloser, error) {
	resp, err := p.sendRequest(ctx, ep, constant.UpstreamPathAnthropicMessages, body)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (p *anthropicProxy) ReadCreateMessageStream(ctx context.Context, stream io.ReadCloser, onEvent func(dto.AnthropicSSEEvent) error) (*dto.AnthropicMessage, error) {
	log := logger.WithCtx(ctx)
	defer func() { _ = stream.Close() }() //nolint:errcheck // ensure stream closed on return

	agg := proxyutil.NewAnthropicSSEStreamAggregator()
	var currentEvent string

	reader := bufio.NewReader(stream)
	for {
		raw, readErr := reader.ReadString('\n')
		line := strings.TrimRight(raw, constant.NewlineCRLF)

		if eventType, ok := strings.CutPrefix(line, constant.SSEEventPrefix); ok {
			currentEvent = eventType
		} else if payload, ok := strings.CutPrefix(line, constant.SSEDataPrefix); ok {
			event := dto.AnthropicSSEEvent{
				Event: currentEvent,
				Data:  []byte(payload),
			}
			if err := forwardAndAggregateSSEEvent(ctx, event, onEvent, agg); err != nil {
				return nil, err
			}
		}

		if readErr != nil {
			if readErr != io.EOF {
				log.Warn("[AnthropicProxy] Read upstream sse error", logger.ErrorFields(readErr)...)
				return nil, &model.UpstreamConnectionError{Cause: readErr}
			}
			break
		}
	}

	if agg.Count() == 0 {
		return nil, nil
	}

	return agg.Message()
}

// forwardAndAggregateSSEEvent 先把 SSE 事件转发给回调，再做增量聚合。
func forwardAndAggregateSSEEvent(ctx context.Context, event dto.AnthropicSSEEvent, onEvent func(dto.AnthropicSSEEvent) error, agg *proxyutil.AnthropicSSEStreamAggregator) error {
	log := logger.WithCtx(ctx)
	if err := onEvent(event); err != nil {
		log.Warn("[AnthropicProxy] OnEvent callback error", logger.ErrorFields(err)...)
		return err
	}
	if err := agg.Add(event); err != nil {
		log.Warn("[AnthropicProxy] Aggregate sse event error", logger.ErrorFields(err)...)
		return err
	}
	return nil
}

func (p *anthropicProxy) ForwardCountTokens(ctx context.Context, ep vo.UpstreamEndpoint, body []byte) (*dto.AnthropicTokensCount, error) {
	log := logger.WithCtx(ctx)

	resp, err := p.sendRequest(ctx, ep, constant.UpstreamPathAnthropicCountTokens, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // ensure body closed on return

	respBody, err := readLimitedUpstreamBody(resp.Body)
	if err != nil {
		log.Error("[AnthropicProxy] Read upstream response error", logger.ErrorFields(err)...)
		return nil, ierr.Wrap(ierr.ErrProxyResponse, err, "read upstream response")
	}

	rsp := &dto.AnthropicTokensCount{}
	if err := sonic.Unmarshal(respBody, rsp); err != nil {
		log.Warn("[AnthropicProxy] Unmarshal upstream response error", logger.ErrorFields(err)...)
		return nil, ierr.Wrap(ierr.ErrProxyResponse, err, "unmarshal upstream response")
	}

	return rsp, nil
}

// sendRequest 构建并发送 Anthropic 协议的上游请求：先过容错守卫（熔断/信号量），再对可重试错误自动重试。
// ctx 融合 drain 广播：优雅退出 soft deadline 到达时取消上游连接，
// 使阻塞的 SSE 读循环返回 context canceled（礼貌断流的前半段）。
// bulkhead 槽位与熔断上报绑定到返回 body 的 Close（见 BindLease）：
// 流式响应在整个消费阶段占用并发槽；body 读错误（非 EOF）经租约翻转
// 计入熔断失败，上游半死（断流）因此能触发熔断。
// drain 派生 ctx 的 cancel 同样绑定 body 的 Close（见 drainCancelBody）：
// 请求 ctx 不随请求结束而 Done，不绑定则每个请求泄漏一个守护 goroutine。
func (p *anthropicProxy) sendRequest(ctx context.Context, ep vo.UpstreamEndpoint, path string, body []byte) (*http.Response, error) {
	ctx, cancelDrain := p.tracker.CancelOnDrain(ctx)
	lease, err := p.guard.Allow(ctx, ep)
	if err != nil {
		cancelDrain()
		return nil, err
	}

	// 以当前端点为作用域准备重试数据：OAuth 改写后的最终 JSON + 压缩结果。
	plan, err := p.buildRequestPlan(ctx, ep, path, body)
	if err != nil {
		lease.Done(true)
		cancelDrain()
		return nil, err
	}

	sendFn := func(attempt int) (*http.Response, error) {
		return p.sendRequestOnce(ctx, ep, plan, attempt)
	}
	resp, err := SendUpstreamWithRetryIf(ctx, constant.ModuleAnthropicProxy, retryableFor(ep), sendFn, upstreamFields(ctx, ep, path)...)
	if err != nil || resp == nil {
		// 未拿到响应体：立即结束租约并上报结果
		lease.Done(!IsCircuitError(err))
		cancelDrain()
		return resp, err
	}
	// 响应头已到达；成功与否延迟到 body 消费完成时判定上报
	resp.Body = p.guard.BindLease(resp.Body, lease, true)
	resp.Body = newDrainCancelBody(resp.Body, cancelDrain)
	return resp, nil
}

// buildRequestPlan 构造端点作用域的重试发送数据。OAuth 改写先于压缩，
// 压缩对象是实际发往上游的最终字节；计数路径由可重放白名单跳过。
func (p *anthropicProxy) buildRequestPlan(ctx context.Context, ep vo.UpstreamEndpoint, path string, body []byte) (*upstreamRequestPlan, error) {
	log := logger.WithCtx(ctx)

	upstreamURL := strings.TrimRight(ep.BaseURL, "/") + path
	finalBody := body
	// OAuth 订阅端点：body 前置身份声明与 metadata（在构造请求前改写，日志记录真实上游请求）
	if ep.AuthType == enum.EndpointAuthOAuthAnthropic {
		transformed, terr := transformAnthropicOAuthBody(body, ep)
		if terr != nil {
			log.Error("[AnthropicProxy] OAuth body transform error", logger.ErrorFields(terr)...)
			return nil, terr
		}
		finalBody = transformed
	}

	compressed := prepareRequestCompression(ctx, RequestCompressionCandidate{
		TargetURL:        upstreamURL,
		Operation:        path,
		Method:           http.MethodPost,
		ExistingEncoding: passthroughContentEncoding(ctx),
		Body:             finalBody,
	})
	return &upstreamRequestPlan{
		Operation: path,
		URL:       upstreamURL,
		JSONBody:  finalBody,
		SendBody:  compressed.Body,
		Compression: upstreamCompressionSummary{
			Encoding:       compressed.Encoding,
			OriginalBytes:  compressed.OriginalBytes,
			SentBytes:      len(compressed.Body),
			EncodeDuration: compressed.EncodeDuration,
			SkipReason:     compressed.SkipReason,
		},
	}, nil
}

// sendRequestOnce 执行单次 Anthropic 协议上游请求发送（不含重试逻辑）。
// 每次重试都基于 plan 重建独立的 http.Request 与可重放 Body/GetBody，长度与发送字节一致。
func (p *anthropicProxy) sendRequestOnce(ctx context.Context, ep vo.UpstreamEndpoint, plan *upstreamRequestPlan, attempt int) (*http.Response, error) {
	log := logger.WithCtx(ctx)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, plan.URL, bytes.NewReader(plan.SendBody))
	if err != nil {
		log.Error("[AnthropicProxy] New request error", logger.ErrorFields(err)...)
		return nil, ierr.Wrap(ierr.ErrProxyRequest, err, "create request")
	}

	// 透传客户端请求头
	applyPassthroughRequestHeaders(ctx, req.Header)
	// 压缩后长度与透传头可能冲突，统一由 ContentLength 表达
	req.Header.Del(constant.HTTPHeaderContentLength)

	if ep.AuthType == enum.EndpointAuthOAuthAnthropic {
		// OAuth 分支：删除透传 x-api-key、覆盖 Authorization、合并 beta、伪装官方 CLI UA
		applyAnthropicOAuthUpstream(req.Header, ep)
	} else {
		req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+ep.APIKey)
		req.Header.Set(constant.HTTPHeaderAPIKey, ep.APIKey)
	}
	req.Header.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	req.Header.Set(constant.HTTPHeaderAnthropicVersion, constant.AnthropicAPIVersion)
	// 仅在实际采用新编码时覆盖 Content-Encoding；否则保留透传语义
	if plan.Compression.Encoding != "" {
		req.Header.Set(constant.HTTPHeaderContentEncoding, plan.Compression.Encoding)
	}

	return sendUpstreamHTTP(ctx, constant.ModuleAnthropicProxy, plan.Operation, ep, attempt, req, plan.JSONBody, plan.Compression)
}
