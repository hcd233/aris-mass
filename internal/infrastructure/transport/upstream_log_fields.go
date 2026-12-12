package transport

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
	"go.uber.org/zap"
)

func upstreamFields(ctx context.Context, ep vo.UpstreamEndpoint, operation string) []zap.Field {
	return []zap.Field{
		zap.Uint("endpointAttempt", util.CtxValueUint(ctx, constant.CtxKeyEndpointAttempt)),
		zap.String("upstreamOperation", operation),
		zap.String("upstreamModel", logger.Identifier(ep.Model)),
		zap.String("upstreamAuthType", string(ep.AuthType)),
	}
}

type providerError struct {
	Type  string                 `json:"type"`
	Code  sonic.NoCopyRawMessage `json:"code"`
	Param string                 `json:"param"`
}

type providerErrorEnvelope struct {
	Error providerError `json:"error"`
}

func providerErrorFields(body []byte) []zap.Field {
	fields := []zap.Field{zap.Int("upstreamErrorBytes", len(body))}
	if len(body) == 0 || len(body) > constant.LogErrorInspectMaxBytes {
		return fields
	}
	var envelope providerErrorEnvelope
	if sonic.Unmarshal(body, &envelope) != nil {
		return fields
	}
	var code string
	if len(envelope.Error.Code) != 0 && sonic.Unmarshal(envelope.Error.Code, &code) != nil {
		var number int64
		if sonic.Unmarshal(envelope.Error.Code, &number) == nil {
			code = strconv.FormatInt(number, constant.DecimalBase)
		}
	}
	return append(fields,
		zap.String("upstreamErrorType", logger.Identifier(envelope.Error.Type)),
		zap.String("upstreamErrorCode", logger.Identifier(code)),
		zap.String("upstreamErrorParam", logger.Identifier(envelope.Error.Param)),
	)
}

// sendUpstreamHTTP observes exactly one HTTP attempt and preserves the provider response for callers.
// body 为压缩前的最终 JSON（OAuth 改写后）：请求日志只从中提取既有白名单摘要，绝不记录压缩字节。
func sendUpstreamHTTP(ctx context.Context, module, operation string, ep vo.UpstreamEndpoint, attempt int, req *http.Request, body []byte, compression upstreamCompressionSummary) (*http.Response, error) {
	log := logger.WithCtx(ctx).With(upstreamFields(ctx, ep, operation)...).With(
		zap.Int("upstreamAttempt", attempt),
		zap.String("upstreamHost", logger.Identifier(req.URL.Hostname())),
	)
	fields := append(logger.RequestFields(body, true), compression.zapFields(attempt)...)
	fields = append(fields,
		zap.String("event", "llm.upstream.request"),
		zap.String("anthropicVersion", logger.Identifier(req.Header.Get(constant.HTTPHeaderAnthropicVersion))),
	)
	log.Info("["+module+"] Sending upstream request", fields...)

	start := time.Now()
	client := httpclient.GetEndpointHTTPClient(ep.AuthType)
	if compression.Encoding != "" {
		// 压缩体重放语义未经上游协议验证，禁止跟随重定向，避免把编码体投递到未授权目标。
		client = withoutRedirects(client)
	}
	resp, err := client.Do(req)
	observedAt := time.Now()
	resultFields := []zap.Field{
		zap.String("event", "llm.upstream.result"),
		zap.Int64("durationMs", observedAt.Sub(start).Milliseconds()),
	}
	if err != nil {
		log.Warn("["+module+"] Upstream connection failed", append(resultFields, logger.ErrorFields(err)...)...)
		return nil, &model.UpstreamConnectionError{Cause: err}
	}

	if ep.AuthType.IsOAuth() {
		if observer, ok := ctx.Value(constant.CtxKeyAttemptTicket).(interface {
			ObserveQuotaHeaders(context.Context, http.Header, time.Time)
		}); ok {
			observer.ObserveQuotaHeaders(ctx, resp.Header, observedAt)
		}
	}
	resultFields = append(resultFields, zap.Int("upstreamStatusCode", resp.StatusCode))
	for _, header := range constant.LogUpstreamRequestIDHeaders {
		if id := logger.Identifier(resp.Header.Get(header)); id != "" {
			resultFields = append(resultFields, zap.String("upstreamRequestID", id))
			break
		}
	}
	if resp.StatusCode != http.StatusOK {
		errorBody, _ := io.ReadAll(resp.Body) //nolint:errcheck // preserve the existing best-effort error response
		_ = resp.Body.Close()                 //nolint:errcheck // close best effort on error path
		log.Warn("["+module+"] Upstream rejected request", append(resultFields, providerErrorFields(errorBody)...)...)
		return nil, &model.UpstreamError{
			StatusCode: resp.StatusCode,
			Headers:    capturePassthroughResponseHeaders(resp.Header),
			Body:       string(errorBody),
		}
	}

	log.Info("["+module+"] Upstream response headers received", resultFields...)
	storePassthroughResponseHeaders(ctx, resp.Header)
	return resp, nil
}
