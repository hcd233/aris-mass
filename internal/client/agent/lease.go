package agent

import (
	"context"
	"time"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// lease 与活动表由 Runner 同一把锁保护。计时器独立于轮询和上行确认。
type lease struct {
	session  string
	deadline time.Time
	stop     context.CancelCauseFunc
	timer    *time.Timer
	released chan struct{}
	prior    <-chan struct{}
}

func leaseDeadline(sent time.Time, leases []wire.Lease, id string) time.Time {
	var deadline time.Time
	for _, v := range leases {
		if v.TaskID != id {
			continue
		}
		maxLease := (constant.AgentOfflineSeconds * time.Second).Milliseconds()
		if !deadline.IsZero() || v.RemainingMs <= expiredLease || v.RemainingMs > maxLease {
			return time.Time{}
		}
		deadline = sent.Add(time.Duration(v.RemainingMs)*time.Millisecond - leaseMargin)
	}
	return deadline
}

func (r *Runner) newLease(stop context.CancelCauseFunc, deadline time.Time) *lease {
	l := &lease{stop: stop, deadline: deadline, released: make(chan struct{})}
	l.timer = time.AfterFunc(time.Until(deadline), func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		// Reset 可能与上一轮已经排队的回调重叠。
		if time.Until(l.deadline) <= expiredLease {
			l.expire()
		}
	})
	return l
}

func (l *lease) renew(deadline time.Time) {
	now := time.Now()
	if !now.Before(l.deadline) || !now.Before(deadline) {
		l.expire()
		return
	}
	l.deadline = deadline
	l.timer.Reset(time.Until(deadline))
}

func (l *lease) expire() {
	l.deadline = time.Time{}
	l.timer.Stop()
	l.stop(context.DeadlineExceeded)
}

func (l *lease) ready(ctx context.Context) error {
	if l.prior != nil {
		select {
		case <-l.prior:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}
