package agentconnection_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/query"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/redis/go-redis/v9"
)

func (f *dispatchFixture) target() wire.Target {
	return wire.Target{MachineID: f.send.MachineID, Harness: f.send.Harness, WorkspaceID: f.send.WorkspaceID, SessionID: f.send.SessionID}
}

func (f *dispatchFixture) subscribe(t *testing.T, store port.Store, after int64) *query.Subscription {
	t.Helper()
	sub, err := query.Subscribe(t.Context(), store, f.owner, wire.StreamQuery{ID: f.send.TaskID, After: after})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sub.Close)
	return sub
}

func (f *dispatchFixture) waitBlocked(ctx context.Context) error {
	select {
	case <-f.blocked:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// 在真实 Redis 命令执行成功后、调用方收到结果前，固定归档或丢失响应的时序。
type afterRedisCommand func(context.Context, redis.Cmder, redis.ProcessHook) error

func (h afterRedisCommand) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h afterRedisCommand) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h afterRedisCommand) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if err := next(ctx, cmd); err != nil {
			return err
		}
		return h(ctx, cmd, next)
	}
}

type replayWriter func([]byte) (int, error)

func (write replayWriter) Write(b []byte) (int, error) { return write(b) }

type idleReplay struct {
	port.Store
	release func()
}

func (r idleReplay) AcquireReader(context.Context, port.Actor, wire.StreamQuery, time.Duration) (func(), error) {
	return r.release, nil
}
func (idleReplay) Read(context.Context, port.Actor, wire.StreamQuery) ([]wire.StreamEvent, error) {
	<-time.After(time.Second)
	return []wire.StreamEvent{}, nil
}

func TestAgentOfflineReadBarrier(t *testing.T) {
	t.Parallel()
	for name, explicit := range map[string]bool{"显式下线": true, "心跳满60秒": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := modelDispatch(t)
			f.deliver(t, f.send)
			id := f.send.TaskID
			f.ack(t, id, eventFixture(t).Events[:3]...)
			page := f.visible(t)
			if len(page.Models) != 2 || len(page.Sessions) != 1 {
				t.Fatal("缺少在线清单")
			}
			q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: f.send.Harness, CatalogID: page.CatalogID}
			sub := f.subscribe(t, cache.NewAgentStore(f.client), 3)
			var body bytes.Buffer
			var writeErr error
			var wg sync.WaitGroup
			defer wg.Wait()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			wg.Go(func() { writeErr = sub.Write(ctx, bufio.NewWriter(&body)) })
			if err := f.waitBlocked(ctx); err != nil {
				t.Fatal(err)
			}
			if explicit {
				if _, err := f.store.Offline(ctx, f.device, wire.OfflineInput{BootID: f.reg.BootID}); err != nil {
					t.Fatal(err)
				}
			} else {
				f.expireHeartbeat(t)
			}
			// 心跳先过期但任务租约仍有效时，也不能暴露活动目标。
			m := f.machine(t)
			if m.Online || m.LastSeenAt.IsZero() || len(m.Harnesses)+len(m.ActiveTasks) != 0 {
				t.Error("离线机器泄漏清单或任务", m)
			}
			if !explicit {
				f.advance(t, id, time.Minute)
			}
			checkOfflineContent(t, f, q)
			wg.Wait()
			if !errors.Is(writeErr, ierr.ErrResourceLocked) || body.Len() != 0 {
				t.Errorf("阻塞读在离线后发出 %d 字节，返回 %v", body.Len(), writeErr)
			}
			if last, reason := sub.Progress(); last != 3 || reason != "" {
				t.Error("关闭订阅不应推进游标或伪造终态", last, reason)
			}
			if n, err := f.client.ZCard(ctx, dispatchPrefix+"readers").Result(); err != nil || n != 0 {
				t.Fatal("读者未释放", n, err)
			}
			if next := f.machine(t); next.Online || !next.LastSeenAt.Equal(m.LastSeenAt) {
				t.Fatal("读取续期了机器", next)
			}
			if state := f.client.HGet(ctx, dispatchPrefix+"task:"+id, "state").Val(); state != "interrupted" {
				t.Fatal("离线仍须结算到期任务", state)
			}
			checkAgentReconnect(t, f, q)
		})
	}

	t.Run("下游已收到首行时离线", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		f.ack(t, f.send.TaskID, eventFixture(t).Events...)
		sub := f.subscribe(t, f.store, 0)
		var lines int
		w := replayWriter(func(b []byte) (int, error) {
			lines += bytes.Count(b, []byte{'\n'})
			_, err := f.store.Offline(t.Context(), f.device, wire.OfflineInput{BootID: f.reg.BootID})
			return len(b), err
		})
		if err := sub.Write(t.Context(), bufio.NewWriterSize(w, 1)); !errors.Is(err, ierr.ErrResourceLocked) || lines != 1 {
			t.Fatal("同批剩余事件仍发往下游", lines, err)
		}
	})
}

func (f *dispatchFixture) expireHeartbeat(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	key := dispatchPrefix + "machine:" + f.device.MachineID
	now, err := f.client.Time(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.client.HSet(ctx, key, "seen", now.Add(-59*time.Second).UnixMilli()).Err(); err != nil {
		t.Fatal(err)
	}
	if !f.machine(t).Online {
		t.Fatal("心跳不足 60 秒就离线")
	}
	if err := f.client.HIncrBy(ctx, key, "seen", -1000).Err(); err != nil {
		t.Fatal(err)
	}
}

func checkOfflineContent(t *testing.T, f *dispatchFixture, q wire.CatalogQuery) {
	t.Helper()
	ctx := t.Context()
	in := wire.StreamQuery{ID: f.send.TaskID}
	if task, err := f.store.Task(ctx, f.owner, in.ID); !errors.Is(err, ierr.ErrResourceLocked) || task != (wire.TaskSummary{}) {
		t.Error("已知任务", task, err)
	}
	page, err := f.store.Catalog(ctx, f.owner, q)
	if !errors.Is(err, ierr.ErrResourceLocked) || len(page.Workspaces)+len(page.Sessions)+len(page.Models) != 0 {
		t.Error("已知清单", err)
	}
	if latest, err := f.store.Latest(ctx, f.owner, f.target()); !errors.Is(err, ierr.ErrResourceLocked) || latest != nil {
		t.Error("最新生成", latest, err)
	}
	if rows, err := f.store.Read(ctx, f.owner, in); !errors.Is(err, ierr.ErrResourceLocked) || len(rows) != 0 {
		t.Error("直接回放", len(rows), err)
	}
	if sub, err := query.Subscribe(ctx, f.store, f.owner, in); !errors.Is(err, ierr.ErrResourceLocked) || sub != nil {
		if sub != nil {
			sub.Close()
		}
		t.Error("新订阅", err)
	}
	if got, err := f.store.Submit(ctx, f.owner, f.send); !errors.Is(err, ierr.ErrResourceLocked) || got != (wire.TaskSummary{}) {
		t.Error("重复提交", got, err)
	}
}

func checkAgentReconnect(t *testing.T, f *dispatchFixture, old wire.CatalogQuery) {
	t.Helper()
	ctx := t.Context()
	other := *f
	other.device.MachineID = strings.Repeat("d", 64)
	other.send.MachineID, other.send.TaskID = other.device.MachineID, uuid.NewString()
	other.catalog.BaseRevision = 0
	if _, err := other.store.Register(ctx, other.device, other.reg); err != nil {
		t.Fatal(err)
	}
	other.publish(t)
	other.deliver(t, other.send)
	if got, err := other.store.Task(ctx, other.owner, other.send.TaskID); err != nil || got.State != "running" {
		t.Fatal("另一台在线设备受影响", got, err)
	}

	f.reg.BootID = uuid.NewString()
	f.catalog.BootID = f.reg.BootID
	if _, err := f.store.Register(ctx, f.device, f.reg); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Catalog(ctx, f.owner, old); !errors.Is(err, ierr.ErrResourceLocked) {
		t.Fatal("新批次开放了旧清单", err)
	}
	f.publish(t)
	got := f.submit(t, f.send)
	if got.State != "interrupted" || got.LastSeq != 4 {
		t.Fatal("同 ID 未返回原任务", got)
	}
	if latest, err := f.store.Latest(ctx, f.owner, f.target()); err != nil || latest == nil || *latest != got {
		t.Fatal("重连后无法核实原任务", latest, err)
	}
	rows, err := f.store.Read(ctx, f.owner, wire.StreamQuery{ID: got.TaskID, After: 3})
	if err != nil || len(rows) != 1 || rows[0].Reason != "interrupted" {
		t.Fatal("在线续读异常", rows, err)
	}
	if n, err := f.client.ZCard(ctx, dispatchPrefix+"queue:"+f.device.MachineID).Result(); err != nil || n != 0 {
		t.Fatal("原任务重复入队", n, err)
	}
}

func TestAgentReplay(t *testing.T) {
	t.Parallel()
	t.Run("断点与握手边界", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		f.deliver(t, f.send)
		id := f.send.TaskID
		events := eventFixture(t).Events
		f.ack(t, id, events...)
		second := cache.NewAgentStore(f.client)
		got, err := second.Task(ctx, f.owner, id)
		if err != nil || got.LastSeq != 5 || got.State != "succeeded" || got.SessionID != f.send.SessionID || got.CreatedAt.Location() != time.UTC {
			t.Fatal(got, err)
		}
		for _, after := range []int64{0, 3, 5} {
			in := wire.StreamQuery{ID: id, After: after}
			rows, err := second.Read(ctx, f.owner, in)
			if err != nil || int64(len(rows)) != 5-after {
				t.Fatal(after, rows, err)
			}
			var body bytes.Buffer
			sub := f.subscribe(t, second, after)
			if err := sub.Write(ctx, bufio.NewWriter(&body)); err != nil {
				t.Fatal(err)
			}
			for i, row := range rows {
				line, err := body.ReadBytes('\n')
				var wireRow wire.StreamEvent
				if err != nil || sonic.Unmarshal(line, &wireRow) != nil || wireRow.TaskID != id || row.Seq != after+int64(i)+1 ||
					row.Seq != wireRow.Seq || wireRow.Type != events[row.Seq-1].Type || wireRow.Text != events[row.Seq-1].Text {
					t.Fatal(row, wireRow, err)
				}
			}
			if body.Len() != 0 {
				t.Fatal(body.String())
			}
		}
		for _, after := range []int64{-1, 6} {
			in := wire.StreamQuery{ID: id, After: after}
			if _, err := second.Read(ctx, f.owner, in); !errors.Is(err, ierr.ErrBadRequest) {
				t.Fatal(err)
			}
			if _, err := query.Subscribe(ctx, second, f.owner, in); !errors.Is(err, ierr.ErrBadRequest) {
				t.Fatal(err)
			}
		}
		in := wire.StreamQuery{ID: id}
		other := port.Actor{UserID: 2}
		if _, err := second.Task(ctx, other, id); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if _, err := second.Read(ctx, other, in); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if _, err := query.Subscribe(ctx, second, other, in); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if _, err := second.Task(ctx, port.Actor{}, id); !errors.Is(err, ierr.ErrUnauthorized) {
			t.Fatal(err)
		}
		if _, err := second.Task(ctx, f.owner, "bad-id"); !errors.Is(err, ierr.ErrBadRequest) {
			t.Fatal(err)
		}
	})

	t.Run("跨批存量与实时事件按同一游标追尾", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		in := eventFixture(t)
		events := in.Events[:3:3]
		for seq := int64(4); seq <= 35; seq++ {
			next := in.Events[3]
			next.Seq = seq
			events = append(events, next)
		}
		f.ack(t, in.TaskID, events...)
		sub := f.subscribe(t, cache.NewAgentStore(f.client), 3)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		var body bytes.Buffer
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := sub.Write(ctx, bufio.NewWriter(&body)); err != nil {
				t.Error(err)
			}
		})
		if err := f.waitBlocked(ctx); err != nil {
			t.Fatal(err)
		}
		last, done := in.Events[3], in.Events[4]
		last.Seq, done.Seq = 36, 37
		f.ack(t, in.TaskID, last, done)
		wg.Wait()
		for seq := int64(4); seq <= 37; seq++ {
			line, err := body.ReadBytes('\n')
			var event wire.StreamEvent
			if err != nil || sonic.Unmarshal(line, &event) != nil || event.Seq != seq || event.TaskID != in.TaskID {
				t.Fatal(seq, event, err)
			}
		}
		if body.Len() != 0 {
			t.Fatal(body.Len())
		}
	})

	t.Run("在线只读最新生成，过期不回退", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		events := eventFixture(t).Events
		f.deliver(t, f.send)
		f.ack(t, f.send.TaskID, events...)
		second := f.send
		second.TaskID = uuid.NewString()
		f.deliver(t, second)
		f.ack(t, second.TaskID, events...)
		history := f.send
		history.Action, history.TaskID, history.Text = "history", uuid.NewString(), ""
		f.deliver(t, history)
		f.ack(t, history.TaskID, events[0], wire.Event{Seq: 2, Type: "done", SessionID: history.SessionID})
		target := f.target()
		got, err := f.store.Latest(ctx, f.owner, target)
		if err != nil || got == nil || got.TaskID != second.TaskID || got.LastSeq != 5 {
			t.Fatal(got, err)
		}
		wrong := target
		wrong.WorkspaceID = strings.Repeat("d", 64)
		if got, err := f.store.Latest(ctx, f.owner, wrong); err != nil || got != nil {
			t.Fatal(got, err)
		}
		wrong.SessionID = ""
		if _, err := f.store.Latest(ctx, f.owner, wrong); !errors.Is(err, ierr.ErrBadRequest) {
			t.Fatal(err)
		}
		if _, err := f.store.Latest(ctx, port.Actor{UserID: 2}, target); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if err := f.client.Expire(ctx, dispatchPrefix+"task:"+second.TaskID, 0).Err(); err != nil {
			t.Fatal(err)
		}
		if got, err := f.store.Latest(ctx, f.owner, target); err != nil || got != nil {
			t.Fatal(got, err)
		}
		if _, err := f.store.Task(ctx, f.owner, second.TaskID); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if _, err := f.store.Task(ctx, f.owner, f.send.TaskID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("等待期间归档后不再发送旧正文，归档回执仍可读", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		f.deliver(t, f.send)
		archive := f.send
		archive.TaskID, archive.Action, archive.Text = uuid.NewString(), "archive", ""
		client := redis.NewClient(&redis.Options{Addr: f.client.Options().Addr, MaxRetries: -1})
		defer client.Close()
		client.AddHook(afterRedisCommand(func(_ context.Context, cmd redis.Cmder, _ redis.ProcessHook) error {
			if cmd.Name() != "xread" {
				return nil
			}
			// 恢复归档前的事件流，模拟撤销索引后尚未来得及清理正文。
			key := dispatchPrefix + "events:" + f.send.TaskID
			snapshot := key + ":snapshot"
			if n, err := f.client.Copy(ctx, key, snapshot, 0, false).Result(); err != nil || n != 1 {
				t.Fatal("未复制归档前的事件流", n, err)
			}
			f.deliver(t, archive)
			f.ack(t, archive.TaskID, wire.Event{Seq: 1, Type: "done", SessionID: archive.SessionID, Title: "旧标题"})
			if ok, err := f.client.RenameNX(ctx, snapshot, key).Result(); err != nil || !ok {
				t.Fatal("未恢复归档前的事件流", err)
			}
			if ok, err := f.client.Expire(ctx, key, time.Minute).Result(); err != nil || !ok {
				t.Fatal("未设置恢复后事件流的过期时间", err)
			}
			return nil
		}))
		sub := f.subscribe(t, cache.NewAgentStore(client), 0)
		in := eventFixture(t)
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := f.waitBlocked(ctx); err != nil {
				t.Error(err)
				return
			}
			if _, err := f.store.Append(ctx, f.device, in); err != nil {
				t.Error(err)
			}
		})
		var body bytes.Buffer
		err := sub.Write(ctx, bufio.NewWriter(&body))
		wg.Wait()
		if !errors.Is(err, ierr.ErrDataNotExists) || body.Len() != 0 {
			t.Fatal(err, body.String())
		}
		if _, err := f.store.Task(ctx, f.owner, in.TaskID); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if _, err := query.Subscribe(ctx, f.store, f.owner, wire.StreamQuery{ID: in.TaskID}); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		if got, err := f.store.Latest(ctx, f.owner, f.target()); err != nil || got != nil {
			t.Fatal(got, err)
		}
		rows, err := f.store.Read(ctx, f.owner, wire.StreamQuery{ID: archive.TaskID})
		if err != nil || len(rows) != 1 || rows[0].Type != "done" || rows[0].Title != "" {
			t.Fatal(rows, err)
		}
		if _, err := f.store.Offline(ctx, f.device, wire.OfflineInput{BootID: f.reg.BootID}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Task(ctx, f.owner, in.TaskID); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal("离线状态泄漏了已撤销的任务", err)
		}
	})

	for name, size := range map[string]int{"批内直写时归档": 1, "批内缓冲区写满时归档": 256} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDispatch(t)
			f.deliver(t, f.send)
			f.ack(t, f.send.TaskID, eventFixture(t).Events...)
			archive := f.send
			archive.TaskID, archive.Action, archive.Text = uuid.NewString(), "archive", ""
			var body bytes.Buffer
			w := replayWriter(func(b []byte) (int, error) {
				first := body.Len() == 0
				n, err := body.Write(b)
				if first {
					f.deliver(t, archive)
					f.ack(t, archive.TaskID, wire.Event{Seq: 1, Type: "done", SessionID: archive.SessionID})
				}
				return n, err
			})
			sub := f.subscribe(t, f.store, 0)
			out := bufio.NewWriterSize(w, size)
			err := sub.Write(t.Context(), out)
			if flushErr := out.Flush(); flushErr != nil {
				t.Fatal(flushErr)
			}
			line, readErr := body.ReadBytes('\n')
			var first wire.StreamEvent
			if readErr != nil || sonic.Unmarshal(line, &first) != nil || first.Seq != 1 || first.Type != "history" {
				t.Fatal("未发出首条记录", readErr)
			}
			if !errors.Is(err, ierr.ErrDataNotExists) || body.Len() != 0 {
				t.Fatalf("归档后又发送 %d 字节，订阅返回 %v", body.Len(), err)
			}
		})
	}

	t.Run("等待期间租约到期，同次读取拿到中断终态", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		in := wire.StreamQuery{ID: f.send.TaskID}
		var wg sync.WaitGroup
		wg.Go(func() {
			rows, err := f.store.Read(ctx, f.owner, in)
			if err != nil || len(rows) != 1 || rows[0].Type != "error" || rows[0].Reason != "interrupted" {
				t.Error(rows, err)
			}
		})
		if err := f.waitBlocked(ctx); err != nil {
			t.Fatal(err)
		}
		f.advance(t, in.ID, 61*time.Second)
		wg.Wait()
	})

	t.Run("取消阻塞不改变任务也不延长租约", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		id := f.send.TaskID
		f.advance(t, id, 45*time.Second)
		sub := f.subscribe(t, f.store, 0)
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := sub.Write(ctx, bufio.NewWriter(io.Discard)); !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		})
		if err := f.waitBlocked(ctx); err != nil {
			t.Fatal(err)
		}
		if stats := f.client.PoolStats(); stats.TotalConns != stats.IdleConns+1 {
			t.Fatal("取消前应有一个阻塞读占用连接", stats)
		}
		cancel()
		wg.Wait()
		if stats := f.client.PoolStats(); stats.TotalConns != stats.IdleConns {
			t.Fatal("取消后仍有连接被占用", stats)
		}
		alive := t.Context()
		got, err := f.store.Task(alive, f.owner, id)
		if err != nil || got.State != "running" || got.LastSeq != 0 {
			t.Fatal(got, err)
		}
		f.advance(t, id, 16*time.Second)
		rows, err := f.store.Read(alive, f.owner, wire.StreamQuery{ID: id})
		if err != nil || len(rows) != 1 || rows[0].Reason != "interrupted" {
			t.Fatal(rows, err)
		}
	})

	t.Run("共享用户订阅限额并给普通请求留出连接，失败后可重试", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		ctx := t.Context()
		in := wire.StreamQuery{ID: f.send.TaskID}
		small := redis.NewClient(&redis.Options{Addr: f.client.Options().Addr, PoolSize: 2, MaxActiveConns: 2})
		defer small.Close()
		second := cache.NewAgentStore(small)
		first := f.subscribe(t, second, 0)
		if _, err := query.Subscribe(ctx, second, f.owner, in); !errors.Is(err, ierr.ErrTooManyRequests) {
			t.Fatal(err)
		}
		if _, err := second.Task(ctx, f.owner, in.ID); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			f.subscribe(t, f.store, 0)
		}
		other := cache.NewAgentStore(f.client)
		if _, err := query.Subscribe(ctx, other, f.owner, in); !errors.Is(err, ierr.ErrTooManyRequests) {
			t.Fatal(err)
		}
		first.Close()
		first.Close()
		retry := f.subscribe(t, second, 0)
		f.ack(t, in.ID, eventFixture(t).Events...)
		failed := replayWriter(func([]byte) (int, error) { return 0, io.ErrClosedPipe })
		if err := retry.Write(ctx, bufio.NewWriter(failed)); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal("写失败仍继续订阅")
		}
		closed := f.subscribe(t, second, 0)
		closed.Close()
		var body bytes.Buffer
		if err := closed.Write(ctx, bufio.NewWriter(&body)); !errors.Is(err, context.Canceled) || body.Len() > 0 {
			t.Fatal("释放后仍读取正文", err, body.Len())
		}
		full := f.subscribe(t, second, 0)
		defer full.Close()
		if _, err := f.store.Offline(ctx, f.device, wire.OfflineInput{BootID: f.reg.BootID}); err != nil {
			t.Fatal(err)
		}
		if _, err := query.Subscribe(ctx, second, f.owner, in); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("本地读者已满时仍应返回离线冲突", err)
		}
	})

	t.Run("握手回执丢失后立即回收名额", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		client := redis.NewClient(&redis.Options{Addr: f.client.Options().Addr, PoolSize: 2, MaxRetries: -1})
		defer client.Close()
		var attempts int
		client.AddHook(afterRedisCommand(func(_ context.Context, cmd redis.Cmder, _ redis.ProcessHook) error {
			if cmd.Name() != "evalsha" && cmd.Name() != "eval" {
				return nil
			}
			attempts++
			if attempts == 4 {
				cancel()
			}
			return io.ErrUnexpectedEOF
		}))
		failing := cache.NewAgentStore(client)
		in := wire.StreamQuery{ID: f.send.TaskID}
		for range 4 {
			if _, err := query.Subscribe(ctx, failing, f.owner, in); !errors.Is(err, ierr.ErrInternal) {
				t.Fatal(err)
			}
		}
		for range 4 {
			f.subscribe(t, f.store, 0)
		}
	})

	t.Run("握手占用最后名额后重试同一令牌", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		for range 3 {
			f.subscribe(t, f.store, 0)
		}
		client := redis.NewClient(&redis.Options{Addr: f.client.Options().Addr, MaxRetries: -1})
		defer client.Close()
		client.AddHook(afterRedisCommand(func(ctx context.Context, cmd redis.Cmder, next redis.ProcessHook) error {
			if cmd.Name() == "evalsha" || cmd.Name() == "eval" {
				return next(ctx, cmd)
			}
			return nil
		}))
		fourth := f.subscribe(t, cache.NewAgentStore(client), 0)
		if _, err := query.Subscribe(t.Context(), f.store, f.owner, wire.StreamQuery{ID: f.send.TaskID}); !errors.Is(err, ierr.ErrTooManyRequests) {
			t.Fatal(err)
		}
		fourth.Close()
		f.subscribe(t, f.store, 0)
	})

	t.Run("空闲十秒逐行保活，六十秒轮转", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			released := make(chan struct{}, 2)
			store := idleReplay{release: func() { released <- struct{}{} }}
			in := wire.StreamQuery{ID: uuid.NewString()}
			sub, err := query.Subscribe(t.Context(), store, port.Actor{UserID: 1}, in)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := query.Subscribe(t.Context(), store, port.Actor{UserID: 1}, in); err != nil {
				t.Fatal(err)
			}
			var ticks int
			capture := replayWriter(func(b []byte) (int, error) {
				ticks++
				if string(b) != "\n" || time.Since(start) != time.Duration(ticks)*10*time.Second {
					t.Fatalf("保活行 %q，已过 %v", b, time.Since(start))
				}
				return len(b), nil
			})
			if err := sub.Write(t.Context(), bufio.NewWriter(capture)); err != nil {
				t.Fatal(err)
			}
			if time.Since(start) != time.Minute || ticks != 5 {
				t.Fatal(time.Since(start), ticks)
			}
			synctest.Wait()
			if len(released) != 2 {
				t.Fatal("握手成功后未安装写入器的订阅也需要超时回收")
			}
		})
	})
}
