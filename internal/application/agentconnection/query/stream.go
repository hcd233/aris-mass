package query

import (
	"bufio"
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

type subscriber struct{ store port.Store }

func NewSubscriber(store port.Store) port.Subscriber {
	return subscriber{store: store}
}

func (s subscriber) Subscribe(ctx context.Context, actor port.Actor, in wire.StreamQuery) (port.Subscription, error) {
	return Subscribe(ctx, s.store, actor, in)
}

type Subscription struct {
	store    port.Store
	actor    port.Actor
	cursor   wire.StreamQuery
	reason   string
	deadline time.Time
	release  func()
	closed   atomic.Bool
}

// Subscribe 在发送响应头前校验游标并占用读者名额。若安装流写入器失败，调用方须调用 Close。
func Subscribe(ctx context.Context, store port.Store, actor port.Actor, in wire.StreamQuery) (*Subscription, error) {
	deadline := time.Now().Add(streamDuration)
	release, err := store.AcquireReader(ctx, actor, in, streamDuration)
	if err != nil {
		return nil, err
	}
	in.ID = strings.Clone(in.ID)
	sub := &Subscription{store: store, actor: actor, cursor: in, deadline: deadline}
	finish := sync.OnceFunc(func() {
		sub.closed.Store(true)
		release()
	})
	// 握手之后写入器可能未启动，或长期阻塞在下游写入。
	expiry := time.AfterFunc(time.Until(deadline), finish)
	sub.release = func() {
		expiry.Stop()
		finish()
	}
	return sub, nil
}

func (s *Subscription) Close() { s.release() }

func (s *Subscription) Progress() (lastSeq int64, reason string) { return s.cursor.After, s.reason }

// Write 使用调用方提供的独立上下文。断线、写入失败和轮转只停止当前读者。
func (s *Subscription) Write(ctx context.Context, w *bufio.Writer) error {
	defer s.Close()
	stream, cancel := context.WithDeadline(ctx, s.deadline)
	defer cancel()
	lastWrite := time.Now()
	for {
		if s.closed.Load() {
			return context.Canceled
		}
		events, err := s.store.Read(stream, s.actor, s.cursor)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Until(s.deadline) <= 0 {
			return nil
		}
		if s.closed.Load() {
			return context.Canceled
		}
		if err != nil || events == nil {
			return err
		}
		if len(events) == 0 && time.Since(lastWrite) < streamHeartbeat {
			continue
		}
		if err := s.flushBatch(stream, w, events); err != nil {
			return err
		}
		lastWrite = time.Now()
		if len(events) > 0 {
			last := events[len(events)-1]
			s.cursor.After = last.Seq
			if last.Type == enum.AgentEventDone || last.Type == enum.AgentEventError {
				s.reason = last.Reason
				return nil
			}
		}
	}
}

func (s *Subscription) flushBatch(ctx context.Context, w *bufio.Writer, events []wire.StreamEvent) error {
	if len(events) == 0 {
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
	}
	var wroteDownstream bool
	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := sonic.Marshal(event)
		if err != nil {
			return ierr.ErrInternal
		}
		line = append(line, '\n')
		// 先按整行边界刷出，避免 bufio 自动用下一条正文的前缀填满缓冲区。
		if w.Buffered() > 0 && len(line) > w.Available() {
			if err := w.Flush(); err != nil {
				return err
			}
			wroteDownstream = true
		}
		// 下游写入可能阻塞到归档之后。只在实际写过下游时复核下一条的访问权。
		if wroteDownstream {
			if _, err := s.store.Task(ctx, s.actor, s.cursor.ID); err != nil {
				return err
			}
		}
		if _, err = w.Write(line); err != nil {
			return err
		}
		wroteDownstream = w.Buffered() == 0
	}
	return w.Flush()
}
