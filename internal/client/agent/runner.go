package agent

import (
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

var ErrConfigChanged = ierr.New(ierr.ErrValidation, configChangeCode)

// RunnerInput 的配置及来源取自注册前的同一次 LoadWithSource，出站方法始终绑定该身份。
type RunnerInput struct {
	Catalog *Catalog
	Events  *EventLog
	Paths   config.Paths
	Config  config.Config
	Source  string
	Poll    func(context.Context, wire.PollInput) (wire.PollResult, error)
	Event   func(context.Context, wire.EventInput) (api.EventReceipt, error)
}

type Runner struct {
	input        RunnerInput
	identity     context.Context
	cancel       context.CancelCauseFunc
	workers      sync.WaitGroup
	configNotice sync.Once
	mu           sync.Mutex
	active       map[string]*lease
	recent       map[string]time.Time
	wake         chan struct{}
	refresh      bool
	draining     bool
	issue        string
}

func NewRunner(in RunnerInput) *Runner {
	return &Runner{
		input: in, active: map[string]*lease{}, recent: map[string]time.Time{}, wake: make(chan struct{}, wakeBuffer),
	}
}

func (r *Runner) Active() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.active)
}

// LastIssue 仅返回本批次最近一次任务异常的固定原因，不含原生工具的错误文本。
func (r *Runner) LastIssue() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.issue
}

// Run 每个注册批次调用一次。停止领取后等待扫描、事件收尾及所有自有进程退出。
func (r *Runner) Run(parent context.Context) error {
	ctx, cancel := context.WithCancelCause(parent)
	if err := r.checkConfig(ctx); err != nil {
		cancel(err)
		return err
	}
	// 普通停止和配置变化允许原身份短暂收尾。认证或批次撤销必须打断所有在途收尾。
	identity, revoke := context.WithCancel(context.WithoutCancel(parent))
	defer revoke()
	r.identity = identity
	r.cancel = func(err error) {
		if !canDrain(err) {
			revoke()
		}
		cancel(err)
	}
	r.workers.Go(func() { r.cancel(r.input.Catalog.Run(ctx)) })
	r.cancel(r.poll(ctx))
	r.workers.Wait()
	return context.Cause(ctx)
}

func (r *Runner) checkConfig(ctx context.Context) error {
	cfg, source, err := config.LoadWithSource(ctx, r.input.Paths)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || source == emptyField || source != r.input.Source || cfg != r.input.Config {
		r.configNotice.Do(func() {
			r.input.Events.Record(LogEntry{Level: enum.AgentLogWarn, Event: enum.AgentLogConfigChanged})
		})
		return ErrConfigChanged
	}
	return nil
}

func (r *Runner) poll(ctx context.Context) error {
	for {
		in, refresh, drained := r.request()
		if drained {
			return errRestart
		}
		token := r.input.Catalog.BeginPoll()
		sent, out, err := r.retryPoll(ctx, in)
		if err != nil {
			return err
		}
		if err := r.checkConfig(ctx); err != nil {
			return err
		}
		r.input.Catalog.ApplyPoll(token, out.CatalogRevisions)
		if in.Capacity == noCapacity {
			out.Task = nil
		}
		r.applyLeases(ctx, sent, out)
		if refresh || out.Task != nil && r.Active() < maxRunning {
			continue
		}
		// 服务端满载时即使本机有空位也会立即空返回。只补足本轮剩余的心跳间隔。
		next := sent.Add(constant.AgentHeartbeatSeconds * time.Second)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.wake:
		case <-time.After(time.Until(next)):
		}
	}
}

// 让唯一的轮询循环决定何时退出：已经发出的领取请求仍须接收结果并完成租约。
func (r *Runner) beginDrain() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.draining = true
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Runner) request() (wire.PollInput, bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// 本次容量快照已计入先前的释放，只有之后的释放才能提前结束等待。
	select {
	case <-r.wake:
	default:
	}
	active := make([]string, emptyList, maxRunning)
	for id, l := range r.active {
		if !l.deadline.IsZero() {
			active = append(active, id)
		}
	}
	slices.Sort(active)
	// 写后仅发一次不领取任务的心跳。它不会被空队列阻塞，获取新版本后立即恢复领取。
	refresh := r.refresh
	r.refresh = false
	capacity := maxRunning - len(r.active)
	if refresh || r.draining {
		capacity = noCapacity
	}
	return wire.PollInput{
		BootID: r.input.Catalog.input.BootID, PollID: uuid.NewString(),
		Capacity: capacity, ActiveTaskIDs: active,
	}, refresh, r.draining && len(r.active) == emptyList
}

func (r *Runner) retryPoll(ctx context.Context, in wire.PollInput) (time.Time, wire.PollResult, error) {
	delay := time.Second
	for {
		if err := r.checkConfig(ctx); err != nil {
			return time.Time{}, wire.PollResult{}, err
		}
		// 排空时只恢复原派单。即使回执已过期，也不能用之前的容量重新领取。
		r.mu.Lock()
		in.ReceiptOnly = r.draining && in.Capacity > noCapacity
		r.mu.Unlock()
		sent := time.Now()
		out, err := r.input.Poll(ctx, in)
		if !api.IsAgentRetryable(err) {
			return sent, out, err
		}
		if err := waitRetry(ctx, &delay); err != nil {
			return time.Time{}, wire.PollResult{}, err
		}
	}
}

func waitRetry(ctx context.Context, delay *time.Duration) error {
	wait := *delay - rand.N(*delay/retryJitterFactor) //nolint:gosec // 仅用于重试退避
	*delay = min(*delay*retryMultiplier, retryCeiling)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

func (r *Runner) applyLeases(ctx context.Context, sent time.Time, out wire.PollResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, l := range r.active {
		l.renew(leaseDeadline(sent, out.Leases, id))
	}
	now := time.Now()
	maps.DeleteFunc(r.recent, func(_ string, until time.Time) bool { return !now.Before(until) })
	in := out.Task
	if in == nil || len(r.active) >= maxRunning || ctx.Err() != nil {
		return
	}
	if r.active[in.TaskID] != nil || !r.recent[in.TaskID].IsZero() || !wire.ValidTaskID(in.TaskID) {
		return
	}
	deadline := leaseDeadline(sent, out.Leases, in.TaskID)
	if !now.Before(deadline) {
		r.recent[strings.Clone(in.TaskID)] = now.Add(pollRetention)
		r.issue = enum.AgentReasonInterrupted
		r.taskEvent(LogEntry{
			Event: enum.AgentLogTaskFailed, Tool: in.Harness, Action: in.Action, Reason: r.issue,
		})
		return
	}
	task, stop := context.WithCancelCause(ctx)
	l := r.newLease(stop, deadline)
	r.active[strings.Clone(in.TaskID)] = l
	busy := !r.reserve(l, in.SessionID)
	r.workers.Go(func() {
		r.execute(
			task,
			*in,
			l,
			busy,
		)
	})
}

// reserve 还要覆盖 create 刚得到原生 ID、尚未发布到清单的窗口。调用者持有 r.mu。
func (r *Runner) reserve(l *lease, session string) bool {
	for _, other := range r.active {
		if session == emptyField || other == l || other.session != session {
			continue
		}
		if !other.deadline.IsZero() {
			return false
		}
		// 旧终态已落地但回执丢失时，poll 可以同时撤销旧租约、交付同会话下一项。
		l.prior = other.released
	}
	l.session = session
	return true
}

func (r *Runner) execute(ctx context.Context, in wire.TaskInput, l *lease, busy bool) {
	var refresh bool
	defer func() { r.release(in.TaskID, l, refresh) }()
	startedAt := time.Now()
	entry := LogEntry{Event: enum.AgentLogTaskStarted, Tool: in.Harness, Action: in.Action}
	r.taskEvent(entry)
	out := newOutbox(
		ctx,
		r.input.Catalog.input.BootID,
		in.TaskID,
		r.input.Event,
	)
	out.bind = func(id string) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if in.Action != enum.AgentActionCreate || l.session != emptyField || !wire.ValidID(id) {
			return native.ErrTargetChanged
		}
		if !r.reserve(l, id) || l.prior != nil {
			return native.ErrBusy
		}
		return r.input.Catalog.bind(in, id)
	}
	done := make(chan error, resultBuffer)
	go func() {
		err := out.send(r.identity)
		if errors.Is(err, ierr.ErrUnauthorized) || errors.Is(err, ierr.ErrNoPermission) {
			r.cancel(err)
		}
		if err != nil {
			l.stop(err)
		}
		done <- err
	}()

	var target native.Target
	var err error
	if busy {
		err = native.ErrBusy
	} else if err = l.ready(ctx); err == nil {
		target, err = r.input.Catalog.Resolve(in)
	}
	if err == nil {
		defer r.input.Catalog.Finish(in)
		err = r.runNative(
			ctx,
			target,
			in,
			out,
		)
	}
	// 原生错误和控制面错误可能共享 ierr 哨兵，只在适配器边界解释原生原因。
	reason := failureReason(err)
	if ctx.Err() != nil && !out.terminal {
		reason = enum.AgentReasonInterrupted
	}
	if errors.Is(err, native.ErrOutputLimit) {
		reason = enum.AgentReasonOutputLimit
		l.stop(err)
	}
	out.finish(reason)
	sendErr := <-done
	if errors.Is(sendErr, native.ErrOutputLimit) {
		reason = enum.AgentReasonOutputLimit
	} else if sendErr != nil && reason == emptyField {
		reason = enum.AgentReasonInterrupted
		entry.TraceID = api.TraceID(sendErr)
	} else if reason == enum.AgentReasonInterrupted && context.Cause(ctx) == sendErr {
		// 发送失败可能先取消正在执行的原生任务；不要把其他任务的失败算到这一条。
		entry.TraceID = api.TraceID(sendErr)
	}
	refresh = reason == emptyField && in.Action != enum.AgentActionHistory
	if reason != emptyField {
		r.mu.Lock()
		r.issue = reason
		r.mu.Unlock()
		entry.Event, entry.Reason = enum.AgentLogTaskFailed, reason
	} else {
		// 只有发送方已核实终态回执，才把本机完成记为成功。
		entry.Event = enum.AgentLogTaskSucceeded
	}
	entry.Duration = time.Since(startedAt)
	r.taskEvent(entry)
}

func (r *Runner) taskEvent(entry LogEntry) {
	if entry.Tool != enum.AgentHarnessCodex && entry.Tool != enum.AgentHarnessPi {
		return
	}
	if !validLogAction(entry.Action) {
		entry.Action = logEmpty
	}
	entry.Level = enum.AgentLogInfo
	if entry.Event == enum.AgentLogTaskFailed {
		entry.Level = enum.AgentLogError
		if !logTaskReason(entry.Reason) {
			entry.Reason = enum.AgentReasonNativeError
		}
	}
	r.input.Events.Record(entry)
}

func (r *Runner) runNative(ctx context.Context, target native.Target, in wire.TaskInput, out *Outbox) error {
	if err := r.checkConfig(ctx); err != nil {
		if errors.Is(err, ErrConfigChanged) {
			r.cancel(err)
		}
		return err
	}
	// 文件检查可能跨越本地截止时刻，计时器回调还没有机会调度。
	r.mu.Lock()
	if l := r.active[in.TaskID]; time.Until(l.deadline) <= expiredLease {
		l.expire()
	}
	r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.Action == enum.AgentActionCreate || in.Action == enum.AgentActionSend {
		out.allowRoute = true
		target.RecordRoutedModel = func(name string) { out.routedModel = native.SafeModelName(name) }
	}
	err := target.Adapter.Run(
		ctx,
		target,
		in,
		out.Emit,
	)
	if err == nil && !out.terminal {
		return native.ErrNative
	}
	return err
}

func (r *Runner) release(id string, l *lease, refresh bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refresh = r.refresh || refresh
	l.timer.Stop()
	l.stop(nil)
	delete(r.active, id)
	close(l.released)
	// 解码后的 ID 可能与包含正文的 JSON 共用底层字符串。
	r.recent[strings.Clone(id)] = time.Now().Add(pollRetention)
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func failureReason(err error) string {
	switch {
	case err == nil:
		return emptyField
	case errors.Is(err, native.ErrTargetChanged):
		return enum.AgentReasonTargetChanged
	case errors.Is(err, native.ErrBusy):
		return enum.AgentReasonBusy
	case errors.Is(err, native.ErrUnsupported):
		return enum.AgentReasonUnsupported
	case errors.Is(err, native.ErrApprovalRequired):
		return enum.AgentReasonApprovalRequired
	case errors.Is(err, native.ErrHistoryChanged):
		return enum.AgentReasonHistoryChanged
	case errors.Is(err, native.ErrOutputLimit):
		return enum.AgentReasonOutputLimit
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return enum.AgentReasonInterrupted
	default:
		return enum.AgentReasonNativeError
	}
}
