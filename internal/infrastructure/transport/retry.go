package transport

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/logger"
)

// IsRetryableError 判断上游错误是否可重试
//
// 可重试：
//   - UpstreamConnectionError（网络层错误）
//   - UpstreamError 且 StatusCode >= 500（5xx 瞬时错误）
//   - UpstreamError 且 StatusCode == 429（Too Many Requests，限流）
//
// 不可重试：UpstreamError 且 StatusCode 为其他 4xx（客户端错误）、其他错误（请求构建失败等）
// 判定逻辑下沉 common/model 的 Retryable()，与 usecase 层换端点判定共用一份。
//
//   - err：错误
//   - 返回 bool：是否可重试
func IsRetryableError(err error) bool {
	var connErr *model.UpstreamConnectionError
	if errors.As(err, &connErr) {
		return connErr.Retryable()
	}
	var upstreamErr *model.UpstreamError
	if errors.As(err, &upstreamErr) {
		return upstreamErr.Retryable()
	}
	return false
}

// CalculateBackoff 计算指数退避 + jitter 的等待时间
//
// 公式：base = min(initial * 2^attempt, max)，backoff = base * (1 + jitterFactor * (2*rand - 1))
//
//   - attempt：当前重试次数（从 0 开始）
//   - initial：初始退避时间
//   - max：最大退避时间
//   - jitterFactor：抖动因子 (0~1)
//   - 返回 time.Duration：退避等待时间
func CalculateBackoff(attempt int, initial, maxBackoff time.Duration, jitterFactor float64) time.Duration {
	base := initial * time.Duration(1<<uint(attempt))
	if base > maxBackoff || base <= 0 {
		base = maxBackoff
	}
	jitter := float64(base) * jitterFactor * (2*rand.Float64() - 1) //nolint:gosec // jitter doesn't need crypto-grade randomness
	return base + time.Duration(jitter)
}

// SendUpstreamWithRetry 包装单次上游请求发送函数，对可重试错误进行指数退避重试
//
// sendFn 每次调用都应重新构建并发送请求（body 为原始字节数组，可重复读取）。
// 重试参数来自 config 全局变量。退避等待期间监听 ctx.Done()。
//
//   - ctx：请求上下文
//   - module：模块名（用于日志前缀，如 "OpenAIProxy"）
//   - 返回 *http.Response：成功响应
//   - 返回 error：错误（不可重试错误、重试耗尽后的最后错误、或 ctx.Err()）
func SendUpstreamWithRetry(ctx context.Context, module string, sendFn func(int) (*http.Response, error), upstream ...zap.Field) (*http.Response, error) {
	return SendUpstreamWithRetryIf(ctx, module, IsRetryableError, sendFn, upstream...)
}

// SendUpstreamWithRetryIf 同 SendUpstreamWithRetry，但由 retryable 决定哪些错误在同端点重试。
func SendUpstreamWithRetryIf(ctx context.Context, module string, retryable func(error) bool, sendFn func(int) (*http.Response, error), upstream ...zap.Field) (*http.Response, error) {
	log := logger.WithCtx(ctx).With(upstream...)
	observe, _ := ctx.Value(constant.CtxKeyUpstreamRetryObserver).(func(error, time.Duration, time.Duration))

	var lastErr error
	maxAttempts := config.UpstreamRetryMaxAttempts

	for attempt := 0; attempt <= maxAttempts; attempt++ {
		started := time.Now()
		resp, err := sendFn(attempt + 1)
		if err == nil {
			return resp, nil
		}

		lastErr = err

		if !retryable(err) {
			return nil, err
		}

		if attempt >= maxAttempts {
			break
		}

		elapsed := time.Since(started)
		backoff := CalculateBackoff(
			attempt,
			config.UpstreamRetryInitialBackoff,
			config.UpstreamRetryMaxBackoff,
			config.UpstreamRetryJitterFactor,
		)

		fields := []zap.Field{
			zap.String("event", "llm.upstream.retry"),
			zap.Int("upstreamAttempt", attempt+1),
			zap.Int("maxAttempts", maxAttempts+1),
			zap.Int64("backoffMs", backoff.Milliseconds()),
		}
		log.Warn("["+module+"] Upstream request failed, retrying", append(fields, logger.ErrorFields(err)...)...)

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			fields := []zap.Field{
				zap.String("event", "llm.upstream.retry_canceled"),
				zap.Int("upstreamAttempt", attempt+1),
			}
			log.Warn("["+module+"] Retry canceled by context", append(fields, logger.ErrorFields(ctx.Err())...)...)
			return nil, ctx.Err()
		case <-timer.C:
			if observe != nil {
				observe(err, elapsed, backoff)
			}
		}
	}

	return nil, lastErr
}

// retryableFor 端点的同端点重试判定：订阅端点的 429 不在同一账号上重试，直接交给跨端点
// fallback 并沉底该账号——同账号退避重试既浪费等待，又是厂商风控会注意的行为。
func retryableFor(ep vo.UpstreamEndpoint) func(error) bool {
	if !ep.AuthType.IsOAuth() {
		return IsRetryableError
	}
	return func(err error) bool {
		var upstreamErr *model.UpstreamError
		if errors.As(err, &upstreamErr) && upstreamErr.StatusCode == http.StatusTooManyRequests {
			return false
		}
		return IsRetryableError(err)
	}
}
