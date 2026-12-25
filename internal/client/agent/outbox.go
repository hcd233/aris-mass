package agent

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/api"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"golang.org/x/sync/semaphore"
)

// Outbox 只服务一个原生任务。适配器顺序调用 Emit，独立发送方直到确认后才归还额度。
type Outbox struct {
	ctx         context.Context
	input       wire.EventInput
	event       func(context.Context, wire.EventInput) (wire.EventResult, error)
	bind        func(string) error
	pending     chan *queuedEvent
	budget      *semaphore.Weighted
	seq         int64
	replayBytes int
	allowRoute  bool
	routedModel string
	terminal    bool
	failure     wire.Event
}

type queuedEvent struct {
	event wire.Event
	size  int
	at    time.Time
}

func newOutbox(
	ctx context.Context,
	bootID string,
	taskID string,
	event func(context.Context, wire.EventInput) (wire.EventResult, error),
) *Outbox {
	in := wire.EventInput{BootID: bootID, TaskID: taskID, Events: []wire.Event{}}
	return &Outbox{ctx: ctx, input: in, event: event, pending: make(chan *queuedEvent, outboxSlots),
		budget: semaphore.NewWeighted(outboxLimit - envelopeReserve)}
}

// Emit 序号仅在进入队列后才生效。超限和持续背压均须中止本机生成。
func (o *Outbox) Emit(event wire.Event) error {
	if err := o.ctx.Err(); err != nil {
		return err
	}
	if o.terminal || event.Seq != unassignedSequence || event.Type == enum.AgentEventError {
		return native.ErrNative
	}
	if event.Type == enum.AgentEventPart {
		if event.Part == nil {
			return native.ErrNative
		}
		return native.EmitPart(
			event.MessageID,
			event.Op,
			*event.Part,
			o.enqueue,
		)
	}
	if event.Type == enum.AgentEventBound {
		if err := o.bind(event.SessionID); err != nil {
			return err
		}
	}
	if o.allowRoute && event.Type == enum.AgentEventDone {
		if event.RoutedModel != emptyField {
			o.routedModel = native.SafeModelName(event.RoutedModel)
		}
		event.RoutedModel = o.routedModel
	} else {
		event.RoutedModel = emptyField
	}
	return o.enqueue(event)
}

func (o *Outbox) enqueue(event wire.Event) error {
	event.Seq = o.seq + sequenceStep
	remaining := maxTaskBytes - o.replayBytes
	if !isTerminal(event) {
		if event.Seq >= maxTaskRecords {
			return native.ErrOutputLimit
		}
		remaining -= terminalReserve
	}
	// 回放按包含 taskId 的帧计量。批次使用同一保守上界，额外预留一个分隔符。
	limit := min(remaining, constant.AgentMaxPageBytes-envelopeReserve-eventSeparatorBytes)
	encode := func() ([]byte, error) {
		return sonic.Marshal(wire.StreamEvent{TaskID: o.input.TaskID, Event: event})
	}
	raw, err := encode()
	// JSON 转义后即使仍有 64 KiB 也可能放不下两份详情，先尝试只保留工具状态或思考占位。
	hasDetail := event.Part != nil && event.Part.Type != enum.AgentPartText
	if err == nil && hasDetail && (remaining < detailReserve || len(raw) > limit) {
		p := native.OmitDetail(*event.Part)
		event.Part = &p
		raw, err = encode()
	}
	if err != nil {
		return native.ErrNative
	}
	if len(raw) > limit {
		return native.ErrOutputLimit
	}
	n := len(raw) + eventSeparatorBytes
	ctx, cancel := context.WithTimeout(o.ctx, backpressure)
	defer cancel()
	if err := o.budget.Acquire(ctx, int64(n)); err != nil {
		return o.blocked()
	}
	// 原生增量可能只是大字符串的一个切片，不能因等待确认而保留完整输入。
	event.Text = strings.Clone(event.Text)
	select {
	case o.pending <- &queuedEvent{event: event, size: n, at: time.Now()}:
		o.seq = event.Seq
		o.replayBytes += len(raw)
		o.terminal = isTerminal(event)
		return nil
	case <-ctx.Done():
		o.budget.Release(int64(n))
		return o.blocked()
	}
}

func (o *Outbox) blocked() error {
	if err := o.ctx.Err(); err != nil {
		return err
	}
	return native.ErrOutputLimit
}

func isTerminal(e wire.Event) bool {
	return e.Type == enum.AgentEventDone || e.Type == enum.AgentEventError
}

func (o *Outbox) finish(reason string) {
	if !o.terminal {
		o.failure = wire.Event{Type: enum.AgentEventError, Reason: reason, Seq: o.seq + sequenceStep, RoutedModel: o.routedModel}
	}
	close(o.pending)
}

type eventBatch struct {
	input    wire.EventInput
	sizes    []int
	terminal bool
	verify   bool
}

func (o *Outbox) batch(first *queuedEvent) (eventBatch, *queuedEvent) {
	b := eventBatch{input: o.input, sizes: []int{}}
	size := envelopeReserve
	if first == nil {
		first = <-o.pending
	}
	var delay time.Duration
	if first != nil {
		delay = time.Until(first.at.Add(flushDelay))
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		if first == nil {
			// close 只在适配器返回后发生。已有 done 时不会再走到这里。
			first = &queuedEvent{event: o.failure, size: terminalReserve}
		}
		if size+first.size > constant.AgentMaxPageBytes {
			return b, first
		}
		size += first.size
		b.input.Events = append(b.input.Events, first.event)
		b.sizes = append(b.sizes, first.size)
		b.terminal = isTerminal(first.event)
		if b.terminal || len(b.input.Events) == batchLimit {
			return b, nil
		}
		select {
		case first = <-o.pending:
		case <-timer.C:
			return b, nil
		}
	}
}

func (o *Outbox) send(identity context.Context) error {
	ctx := o.ctx
	var carry *queuedEvent
	var drain context.CancelFunc
	for {
		b, next := o.batch(carry)
		carry = next
		err := o.transmit(ctx, &b)
		// 取消先打断阻塞请求或退避。只有原身份仍有效时才用同一未确认前缀限时收尾。
		if err != nil && drain == nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) && canDrain(context.Cause(ctx)) {
			ctx, drain = context.WithTimeout(identity, drainTimeout)
			err = o.transmit(ctx, &b)
		}
		if err != nil || b.terminal {
			if drain != nil {
				drain()
			}
			return err
		}
	}
}

func canDrain(cause error) bool {
	return errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) ||
		errors.Is(cause, ErrConfigChanged) || errors.Is(cause, native.ErrOutputLimit)
}

func (o *Outbox) transmit(ctx context.Context, b *eventBatch) error {
	delay := time.Second
	for len(b.input.Events) > emptyList {
		if err := ctx.Err(); err != nil {
			return err
		}
		in := b.input
		if b.verify {
			in.Events = in.Events[:verifyPrefixLength]
		}
		ack, err := o.event(ctx, in)
		if api.IsAgentRetryable(err) {
			if err := waitRetry(ctx, &delay); err != nil {
				return err
			}
			continue
		}
		if errors.Is(err, ierr.ErrResourceLocked) && !b.verify {
			b.verify = true
			continue
		}
		if err != nil {
			return err
		}
		if err := o.confirm(b, ack); err != nil {
			return err
		}
		delay = time.Second
	}
	return nil
}

func (o *Outbox) confirm(b *eventBatch, ack wire.EventResult) error {
	items := b.input.Events
	if ack.AckSeq < items[firstIndex].Seq || ack.AckSeq > items[len(items)-indexToCount].Seq {
		return ierr.ErrProxyResponse
	}
	n := int(ack.AckSeq-items[firstIndex].Seq) + indexToCount
	last := items[n-indexToCount]
	switch ack.State {
	case enum.AgentStateRunning:
		if isTerminal(last) {
			return ierr.ErrProxyResponse
		}
	case enum.AgentStateSucceeded:
		if last.Type != enum.AgentEventDone {
			return ierr.ErrProxyResponse
		}
	case enum.AgentStateInterrupted:
		if last.Reason != enum.AgentReasonInterrupted {
			return ierr.ErrProxyResponse
		}
	case enum.AgentStateFailed:
		// 服务端到达回放上限时也可能主动以 error 终结仍在生成的任务。
		if last.Type != enum.AgentEventError {
			return native.ErrOutputLimit
		}
	default:
		return ierr.ErrProxyResponse
	}
	if b.verify {
		n = verifyPrefixLength
	}
	for i := range n {
		if items[i].Type != enum.AgentEventError {
			o.budget.Release(int64(b.sizes[i]))
		}
	}
	clear(items[:n])
	b.input.Events = items[n:]
	b.sizes = b.sizes[n:]
	return nil
}
