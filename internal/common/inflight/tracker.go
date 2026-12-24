package inflight

import (
	"context"
	"sync"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/logger"
	"go.uber.org/zap"
)

type Tracker struct {
	mu         sync.Mutex
	active     int
	draining   bool
	drainCtx   context.Context
	beginDrain context.CancelFunc
	done       chan struct{}
	cancelCh   chan struct{}
	cancelOnce sync.Once
}

func NewTracker() *Tracker {
	ctx, cancel := context.WithCancel(context.Background())
	return &Tracker{done: make(chan struct{}), cancelCh: make(chan struct{}), drainCtx: ctx, beginDrain: cancel}
}

func (t *Tracker) Track() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.draining {
		return false
	}
	t.active++
	return true
}

// TrackRequest 在同步 handler 内为其后续工作保留名额；独立调用仍须通过正常准入。
func (t *Tracker) TrackRequest(ctx context.Context) bool {
	if ctx.Value(constant.CtxKeyInflightTracker) != t {
		return t.Track()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active == 0 {
		return false // 不能用已结束请求的上下文重新打开已排空的 tracker。
	}
	t.active++
	return true
}

func (t *Tracker) Untrack() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.active--
	if t.draining && t.active == 0 {
		close(t.done)
	}
}

// BeginDrain 原子地关闭准入；已经放行的请求仍可运行并提交收尾任务。
func (t *Tracker) BeginDrain() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.draining {
		return
	}
	t.draining = true
	t.beginDrain()
	if t.active == 0 {
		close(t.done)
	}
}

// OnBeginDrain 在停止准入时结束可重连的读者，不影响仍有自然收尾时间的上游请求。
func (t *Tracker) OnBeginDrain(cancel context.CancelFunc) func() bool {
	return context.AfterFunc(t.drainCtx, cancel)
}

// Drain 先等请求自然结束，soft 到点取消上游，再等 hard 让在途请求收尾。
// 父上下文取消立即广播并结束等待，不另起可能永久阻塞的等待协程。
func (t *Tracker) Drain(ctx context.Context, soft, hard time.Duration) bool {
	t.BeginDrain()
	select {
	case <-t.done:
		return true
	case <-ctx.Done():
		t.broadcastCancel()
		return false
	case <-time.After(soft):
		t.broadcastCancel()
		logger.WithCtx(ctx).Warn("[Inflight] Canceling inflight requests at soft deadline", zap.Duration("softTimeout", soft))
	}
	select {
	case <-t.done:
		return true
	case <-ctx.Done():
		return false
	case <-time.After(hard):
		logger.WithCtx(ctx).Warn("[Inflight] Requests still active at hard deadline", zap.Duration("hardTimeout", hard))
		return false
	}
}

// CancelOnDrain 返回 ctx 的派生 context 及其 cancel：drain soft deadline 广播时取消派生 ctx，
// 使依赖该 ctx 的阻塞操作（如上游 SSE 读）退出。
//
// 调用方必须在请求生命周期结束（上游 body Close 或出错立即返回）时调用 cancel：
// fiber/fasthttp 的请求 ctx 不随请求结束而 Done（RequestCtx.Done 返回 nil channel），
// 派生 ctx 不会自然结束，守护 goroutine 与 ctx 若无人显式 cancel 会随请求累积泄漏
// （生产实测每个上游请求泄漏一个 goroutine，24h 内 goroutine 随 LLM 代理流量阶梯上涨）。
//
//   - 返回 context.Context：派生 ctx
//   - 返回 context.CancelFunc：结束函数，幂等，body Close 时必须调用
func (t *Tracker) CancelOnDrain(ctx context.Context) (context.Context, context.CancelFunc) {
	derived, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-t.cancelCh:
			cancel()
		case <-derived.Done():
		}
	}()
	return derived, cancel
}

func (t *Tracker) broadcastCancel() {
	t.cancelOnce.Do(func() { close(t.cancelCh) })
}

func (t *Tracker) IsDraining() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.draining
}
