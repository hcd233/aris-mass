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

type Subscription struct {
	store    port.Store
	actor    port.Actor
	cursor   wire.StreamQuery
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
		if err := flushBatch(stream, w, events); err != nil {
			return err
		}
		lastWrite = time.Now()
		if len(events) > 0 {
			last := events[len(events)-1]
			s.cursor.After = last.Seq
			if last.Type == enum.AgentEventDone || last.Type == enum.AgentEventError {
				return nil
			}
		}
	}
}

func flushBatch(ctx context.Context, w *bufio.Writer, events []wire.StreamEvent) error {
	if len(events) == 0 {
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
	}
	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := sonic.Marshal(event)
		if err != nil {
			return ierr.ErrInternal
		}
		if _, err = w.Write(append(data, '\n')); err != nil {
			return err
		}
	}
	return w.Flush()
}
