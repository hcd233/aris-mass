// Package response 把 handler / middleware 的结果写成统一 HTTP 响应：业务错误映射、JSON 包装与代理结果适配。
package response

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"

	"github.com/bytedance/sonic"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gofiber/fiber/v3"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/samber/lo"
)

func WrapHTTPResponse[rspT any](rsp rspT, err error) (*dto.HTTPResponse[rspT], error) {
	return &dto.HTTPResponse[rspT]{
		Body: rsp,
	}, err
}

func WriteErrorResponse(bodyWriter io.Writer, err *model.Error) error {
	_, writeErr := bodyWriter.Write(lo.Must1(sonic.Marshal(&dto.CommonRsp{Error: err})))
	return writeErr
}

func WriteErrorHTTPResponse(ctx huma.Context, statusCode int, err *model.Error) error {
	ctx.SetStatus(statusCode)
	ctx.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	return WriteErrorResponse(ctx.BodyWriter(), err)
}

// SendStreamWriter 在已准入的 handler 内保留计数，直到 writer 及其 defer 全部结束。
// 不能包装已注册的 BodyStream：fasthttp 替换流时会关闭原 reader，且 reader 关闭并不等待 writer。
func SendStreamWriter(c fiber.Ctx, write func(*bufio.Writer)) error {
	tracker := fiber.Locals[*inflight.Tracker](c, constant.CtxKeyInflightTracker)
	if tracker == nil {
		return c.SendStreamWriter(write)
	}
	// 此时 middleware 仍持有请求计数，不是一次新的请求准入。
	if !tracker.TrackRequest(c) {
		return fiber.ErrServiceUnavailable
	}
	release := sync.OnceFunc(tracker.Untrack)
	err := c.SendStreamWriter(func(w *bufio.Writer) {
		defer release()
		write(w)
	})
	if err != nil {
		release()
	}
	return err
}

// streamLifecycle 承载包裹"真实流式写入"的起止回调。
//
// 必须在 SendStreamWriter 的回调内部触发，而非在注册阶段：
// fiber/fasthttp 的 SendStreamWriter 只是把写函数登记到响应上，注册后立即返回，
// 真正的流式写入要等 handler 链返回后由 fasthttp 在连接写阶段调用。
// 若在注册前后 bracket，回调会在微秒内 start→end，导致 SSE 并发 gauge 恒为 0。
type streamLifecycle struct {
	onStart func()
	onEnd   func()
}

type streamLifecycleKeyType struct{}

var streamLifecycleKey streamLifecycleKeyType

// WithStreamLifecycle 在 ctx 上挂载流式写入的起止回调。
//
// onStart 在真正开始向客户端写流时触发，onEnd 在流结束（含异常/中断）时触发；
// 二者由 adapter.wrapStreamResult 在 SendStreamWriter 回调内部 bracket 真实写入过程。
func WithStreamLifecycle(ctx context.Context, onStart, onEnd func()) context.Context {
	return context.WithValue(ctx, streamLifecycleKey, streamLifecycle{onStart: onStart, onEnd: onEnd})
}

func streamLifecycleFromContext(ctx context.Context) streamLifecycle {
	lc, _ := ctx.Value(streamLifecycleKey).(streamLifecycle)
	return lc
}

type JSONResponseWriter struct {
	HumaCtx huma.Context
	Ctx     context.Context
}

func WrapJSONResponse(ctx context.Context, handler func(writer JSONResponseWriter)) *huma.StreamResponse {
	return &huma.StreamResponse{
		Body: func(humaCtx huma.Context) {
			handler(JSONResponseWriter{HumaCtx: humaCtx, Ctx: ctx})
		},
	}
}

func WriteUpstreamError(writer JSONResponseWriter, err error, fallbackBody []byte) {
	log := logger.WithCtx(writer.Ctx)
	var upstreamErr *model.UpstreamError
	if errors.As(err, &upstreamErr) {
		for k, v := range upstreamErr.Headers {
			writer.HumaCtx.SetHeader(k, v)
		}
		writer.HumaCtx.SetStatus(upstreamErr.StatusCode)
		writer.HumaCtx.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
		_, _ = writer.HumaCtx.BodyWriter().Write([]byte(upstreamErr.Body)) //nolint:errcheck // best-effort write in stream error handler
		return
	}
	log.Error("[ProxyService] Proxy error", logger.ErrorFields(err)...)
	writer.HumaCtx.SetStatus(fiber.StatusBadGateway)
	writer.HumaCtx.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	_, _ = writer.HumaCtx.BodyWriter().Write(fallbackBody) //nolint:errcheck // best-effort write in stream error handler
}
