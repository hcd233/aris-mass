package agentconnection_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/redis/go-redis/v9"
)

const dispatchPrefix = "aris:agent:{u:1}:"

type dispatchFixture struct {
	client        *redis.Client
	db            *miniredis.Miniredis
	blocked       chan struct{}
	store         port.Store
	device, owner port.Actor
	reg           wire.RegisterInput
	catalog       wire.ReportInput
	send          wire.TaskInput
}

func sendFixture(t *testing.T) wire.TaskInput {
	t.Helper()
	raw, err := os.ReadFile("fixtures/requests/send.json")
	if err != nil {
		t.Fatal(err)
	}
	var send wire.TaskInput
	if err := sonic.Unmarshal(raw, &send); err != nil {
		t.Fatal(err)
	}
	return send
}

func newDispatch(t *testing.T) *dispatchFixture {
	t.Helper()
	client, db := startAgentRedis(t)
	f := &dispatchFixture{
		client: client, db: db, blocked: make(chan struct{}), owner: port.Actor{UserID: 1},
		send: sendFixture(t), catalog: catalogFixture(t),
	}
	// miniredis 的 INFO 不提供 blocked_clients；在服务端观察首条阻塞读，仍由它执行命令。
	notify := sync.OnceFunc(func() { close(f.blocked) })
	db.Server().SetPreHook(func(_ *server.Peer, cmd string, args ...string) bool {
		if cmd == "XREAD" && slices.Contains(args, "block") {
			notify()
		}
		return false
	})
	f.store = cache.NewAgentStore(f.client)
	f.device = port.Actor{UserID: 1, APIKeyID: 2, MachineID: f.send.MachineID}
	f.reg = wire.RegisterInput{BootID: f.catalog.BootID, Name: "demo", OS: "darwin", Arch: "arm64", Version: "1", ProtocolVersion: 1}
	if _, err := f.store.Register(t.Context(), f.device, f.reg); err != nil {
		t.Fatal(err)
	}
	if err := f.client.HSet(t.Context(), dispatchPrefix+"machine:"+f.device.MachineID, "codex:revision", 12).Err(); err != nil {
		t.Fatal(err)
	}
	f.publish(t)
	return f
}

func (f *dispatchFixture) publish(t *testing.T) {
	t.Helper()
	f.catalog.Generation++
	if out, err := f.store.Report(t.Context(), f.device, f.catalog); err != nil || !out.Committed {
		t.Fatal(out, err)
	}
}

func (f *dispatchFixture) submit(t *testing.T, in wire.TaskInput) wire.TaskSummary {
	t.Helper()
	got, err := f.store.Submit(t.Context(), f.owner, in)
	if err != nil || got.TaskID != in.TaskID || got.MachineID != in.MachineID || got.CreatedAt.IsZero() || got.UpdatedAt.Before(got.CreatedAt) {
		t.Fatal(got, err)
	}
	return got
}

func (f *dispatchFixture) pollInput(capacity int, ids ...string) wire.PollInput {
	return wire.PollInput{BootID: f.reg.BootID, PollID: uuid.NewString(), Capacity: capacity, ActiveTaskIDs: append([]string{}, ids...)}
}

func (f *dispatchFixture) poll(t *testing.T, in wire.PollInput) wire.PollResult {
	t.Helper()
	got, err := f.store.Poll(t.Context(), f.device, in)
	if err != nil || got.ServerTime.IsZero() || got.CatalogRevisions["codex"] != 12 || got.Leases == nil {
		t.Fatal(got, err)
	}
	return got
}

func (f *dispatchFixture) machine(t *testing.T) wire.Machine {
	t.Helper()
	list, err := f.store.Machines(t.Context(), f.owner)
	if err != nil || len(list.Machines) != 1 {
		t.Fatal(list, err)
	}
	return list.Machines[0]
}

// 挪动 Redis 截止时间，机器的心跳保持不变。
func (f *dispatchFixture) advance(t *testing.T, taskID string, d time.Duration) {
	t.Helper()
	if err := f.client.ZIncrBy(t.Context(), dispatchPrefix+"active:"+f.device.MachineID, -float64(d.Milliseconds()), taskID).Err(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentPollReceiptExpiry(t *testing.T) {
	t.Parallel()
	for name, empty := range map[string]bool{"已派任务": false, "空回执": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := newDispatch(t)
			p := f.pollInput(1)
			if empty {
				// 已不在活动集的任务使这轮立即结束，仍保留正容量。
				p.ActiveTaskIDs = []string{uuid.NewString()}
			} else {
				f.submit(t, f.send)
			}
			first := f.poll(t, p)
			if (first.Task == nil) != empty {
				t.Fatal(first)
			}
			// miniredis 的键 TTL 和 Redis TIME 独立推进。重连只恢复心跳，不开始下一轮。
			const elapsed = 121 * time.Second
			f.db.FastForward(elapsed)
			f.db.SetTime(first.ServerTime.Add(elapsed))
			receipt := dispatchPrefix + "poll:" + f.device.MachineID + ":" + p.BootID + ":" + p.PollID
			if f.db.Exists(receipt) {
				t.Fatal("短期回执未过期")
			}
			if _, err := f.store.Register(ctx, f.device, f.reg); err != nil {
				t.Fatal(err)
			}
			next := f.send
			next.TaskID = uuid.NewString()
			f.submit(t, next)
			original := p
			p.ReceiptOnly = true // 排空保留原 PollID、容量与活动任务，只查询回执。
			wrong := f.device
			wrong.APIKeyID++
			if _, err := f.store.Poll(ctx, wrong, p); !errors.Is(err, ierr.ErrNoPermission) {
				t.Fatal("重试绕过设备密钥", err)
			}
			other := f.device
			other.UserID++
			if _, err := f.store.Poll(ctx, other, p); !errors.Is(err, ierr.ErrDataNotExists) {
				t.Fatal("重试绕过租户隔离", err)
			}
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					got, err := f.store.Poll(ctx, f.device, p)
					if err != nil || got.Task != nil || len(got.Leases) != 0 {
						t.Errorf("过期后重试不能再次领取：%v %v", got, err)
					}
				})
			}
			wg.Wait()
			if got := f.poll(t, original); got.Task != nil || len(got.Leases) != 0 {
				t.Fatal("迟到的原请求重复领取", got)
			}
			changed := p
			changed.Capacity = 0
			if _, err := f.store.Poll(ctx, f.device, changed); !errors.Is(err, ierr.ErrDataExists) {
				t.Fatal("过期后同一轮询未校验摘要", err)
			}
			if got := f.submit(t, next); got.State != "queued" {
				t.Fatal("后续任务已被重复领取", got.State)
			}
			if got := f.poll(t, f.pollInput(1)); got.Task == nil || *got.Task != next {
				t.Fatal("新轮询未拿到待派任务", got)
			}
		})
	}
}

func TestAgentPollReceiptEviction(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	f.submit(t, f.send)
	p := f.pollInput(1)
	f.poll(t, p)
	f.advance(t, f.send.TaskID, 20*time.Second)
	// 原租约仍有效。排空时只重取已派任务，不续租，不领取下一项。
	p.ReceiptOnly = true
	next := f.send
	next.TaskID, next.Action, next.SessionID = uuid.NewString(), "create", ""
	f.submit(t, next)
	got := f.poll(t, p)
	if got.Task == nil || *got.Task != f.send {
		t.Fatal("未返回已派任务", got)
	}
	if len(got.Leases) != 1 || got.Leases[0].RemainingMs > 40000 {
		t.Fatal("重试延长了原租约", got)
	}
	f.db.Del(dispatchPrefix + "poll:" + f.device.MachineID + ":" + p.BootID + ":" + p.PollID)
	if got := f.poll(t, p); got.Task != nil || len(got.Leases) != 0 {
		t.Fatal("短回执被逐出后不应领取新任务", got)
	}
	if err := f.db.Set(dispatchPrefix+"revoked:2", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Poll(t.Context(), f.device, p); !errors.Is(err, ierr.ErrNoPermission) {
		t.Fatal("回执重取未检查撤权", err)
	}
}

func TestAgentDispatch(t *testing.T) {
	t.Parallel()
	t.Run("在线幂等先于准入校验且同会话串行", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				got, err := f.store.Submit(ctx, f.owner, f.send)
				if err != nil || got.TaskID != f.send.TaskID || got.State != "queued" {
					t.Errorf("concurrent submit %v %v", got, err)
				}
			})
		}
		wg.Wait()
		if tasks := f.machine(t).ActiveTasks; len(tasks) != 1 || tasks[0].SessionID != f.send.SessionID || tasks[0].State != "queued" {
			t.Fatal(tasks)
		}
		in := f.send
		in.Text += "x"
		if _, err := f.store.Submit(ctx, f.owner, in); !errors.Is(err, ierr.ErrDataExists) {
			t.Fatal(err)
		}
		if _, err := f.store.Submit(ctx, port.Actor{UserID: 2}, f.send); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		in.TaskID = uuid.NewString()
		in.Action, in.Text = "history", ""
		if _, err := f.store.Submit(ctx, f.owner, in); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
		key := dispatchPrefix + "latest:" + in.MachineID + ":codex:" + in.WorkspaceID + ":" + in.SessionID
		if id := f.client.Get(ctx, key).Val(); id != f.send.TaskID {
			t.Fatal(id)
		}
		if got := f.poll(t, f.pollInput(0)); got.Task != nil || len(got.Leases) != 0 {
			t.Fatal(got)
		}
		p := f.pollInput(1)
		got := f.poll(t, p)
		if got.Task == nil || *got.Task != f.send || len(got.Leases) != 1 || got.Leases[0].RemainingMs != 60000 {
			t.Fatal(got)
		}
		f.advance(t, f.send.TaskID, 20*time.Second)
		got = f.poll(t, p)
		if got.Task == nil || *got.Task != f.send || len(got.Leases) != 1 || got.Leases[0].RemainingMs > 40000 {
			t.Fatal(got)
		}
		changed := p
		changed.Capacity = 0
		if _, err := f.store.Poll(ctx, f.device, changed); !errors.Is(err, ierr.ErrDataExists) {
			t.Fatal(err)
		}
		heartbeat := f.pollInput(0, f.send.TaskID)
		if got = f.poll(t, heartbeat); got.Task != nil || len(got.Leases) != 1 || got.Leases[0].RemainingMs != 60000 {
			t.Fatal(got)
		}
		f.advance(t, f.send.TaskID, 61*time.Second)
		if got = f.poll(t, f.pollInput(0, f.send.TaskID)); len(got.Leases) != 0 {
			t.Fatal(got)
		}
		if got := f.submit(t, f.send); got.State != "interrupted" || got.LastSeq != 1 || got.Reason != "interrupted" {
			t.Fatal(got)
		}
		if got := f.submit(t, in); got.State != "queued" {
			t.Fatal(got)
		}
		if got := f.poll(t, p); got.Task != nil || len(got.Leases) != 0 {
			t.Fatal(got)
		}
		if got := f.poll(t, f.pollInput(1)); got.Task == nil || *got.Task != in {
			t.Fatal(got)
		}
		if id := f.client.Get(ctx, key).Val(); id != f.send.TaskID {
			t.Fatal(id)
		}
		off := wire.OfflineInput{BootID: f.reg.BootID}
		for range 2 {
			if out, err := f.store.Offline(ctx, f.device, off); err != nil || !out.Offline {
				t.Fatal(out, err)
			}
		}
		if m := f.machine(t); m.Online || len(m.ActiveTasks) != 0 {
			t.Fatal(m)
		}
		if _, err := f.store.Submit(ctx, f.owner, f.send); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("离线不能用重复提交取中断回执", err)
		}
		if n := f.client.XLen(ctx, dispatchPrefix+"events:"+f.send.TaskID).Val(); n != 1 {
			t.Fatal(n)
		}
		if f.client.HExists(ctx, dispatchPrefix+"task:"+f.send.TaskID, "input").Val() {
			t.Fatal("终态仍保留待投递正文")
		}
		if ttl := f.client.TTL(ctx, dispatchPrefix+"task:"+in.TaskID).Val(); ttl <= 9*time.Minute || ttl > 10*time.Minute {
			t.Fatal(ttl)
		}
		in.TaskID = uuid.NewString()
		if _, err := f.store.Submit(ctx, f.owner, in); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
	})
	t.Run("同会话竞争与跨设备隔离", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		var wg sync.WaitGroup
		winners := make(chan wire.TaskInput, 2)
		for range 2 {
			wg.Go(func() {
				in := f.send
				in.TaskID = uuid.NewString()
				if _, err := f.store.Submit(ctx, f.owner, in); err == nil {
					winners <- in
				} else if !errors.Is(err, ierr.ErrResourceLocked) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if len(winners) != 1 {
			t.Fatal("同一会话只能受理一项任务")
		}
		in := <-winners
		p := f.pollInput(1)
		if got := f.poll(t, p); got.Task == nil || *got.Task != in {
			t.Fatal(got)
		}
		f.advance(t, in.TaskID, 20*time.Second)
		other := f.device
		other.MachineID = strings.Repeat("d", 64)
		if _, err := f.store.Register(ctx, other, f.reg); err != nil {
			t.Fatal(err)
		}
		got, err := f.store.Poll(ctx, other, f.pollInput(0, in.TaskID))
		if err != nil || got.Task != nil || len(got.Leases) != 0 {
			t.Fatal(got, err)
		}
		if got := f.poll(t, p); len(got.Leases) != 1 || got.Leases[0].RemainingMs > 40000 {
			t.Fatal("另一设备续期了该任务")
		}
		lock := dispatchPrefix + "lock:" + in.MachineID + ":codex:" + in.WorkspaceID + ":" + in.SessionID
		if err := f.client.Set(ctx, lock, f.send.TaskID, time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
		f.advance(t, in.TaskID, 61*time.Second)
		if _, err := f.store.Submit(ctx, f.owner, f.send); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("过期任务错误地释放了其他持有者的锁", err)
		}
	})
	t.Run("目标完整性与能力交集", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		check := func(in wire.TaskInput, want error) {
			t.Helper()
			if _, err := f.store.Submit(ctx, f.owner, in); !errors.Is(err, want) {
				t.Fatalf("want %v, got %v", want, err)
			}
		}
		other := f.catalog.Workspaces[0]
		other.WorkspaceID = strings.Repeat("e", 64)
		f.catalog.Workspaces = append(f.catalog.Workspaces, other)
		f.catalog.Sessions[0].Busy = true
		f.publish(t)
		in := f.send
		in.WorkspaceID = other.WorkspaceID
		check(in, ierr.ErrDataNotExists)
		check(f.send, ierr.ErrResourceLocked)
		f.catalog.Sessions[0].Busy = false
		f.catalog.Sessions[0].Capabilities = []string{"history"}
		f.publish(t)
		check(f.send, ierr.ErrResourceLocked)
		f.catalog.Sessions[0].Capabilities = []string{"history", "send"}
		f.catalog.Capabilities = []string{"history", "create"}
		f.publish(t)
		check(f.send, ierr.ErrResourceLocked)
		f.catalog.Capabilities = append(f.catalog.Capabilities, "send")
		f.catalog.Workspaces[0].Available = false
		f.publish(t)
		check(f.send, ierr.ErrResourceLocked)
		in = f.send
		in.Action, in.SessionID = "create", ""
		check(in, ierr.ErrResourceLocked)
		f.catalog.Sessions[0].Busy = true
		f.publish(t)
		in = f.send
		in.Text, in.Action = "", "history"
		f.submit(t, in)
		in.TaskID = uuid.NewString()
		check(in, ierr.ErrResourceLocked)
		f.catalog.Sessions = []wire.Session{}
		f.publish(t)
		create := f.send
		create.Action, create.SessionID, create.WorkspaceID, create.TaskID = "create", "", other.WorkspaceID, uuid.NewString()
		f.submit(t, create)
		got := f.poll(t, f.pollInput(1))
		if got.Task == nil || *got.Task != create {
			t.Fatal(got)
		}
		in.TaskID = f.send.TaskID
		if got := f.submit(t, in); got.State != "failed" || got.Reason != "target_changed" {
			t.Fatal(got)
		}
	})
	t.Run("限制活动数量和运行并发", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		for i := range 16 {
			s := f.catalog.Sessions[0]
			s.SessionID = fmt.Sprintf("%064x", i+1)
			f.catalog.Sessions = append(f.catalog.Sessions, s)
		}
		f.publish(t)
		for i, s := range f.catalog.Sessions {
			in := f.send
			in.TaskID, in.SessionID = uuid.NewString(), s.SessionID
			_, err := f.store.Submit(ctx, f.owner, in)
			if i < 16 && err != nil || i == 16 && !errors.Is(err, ierr.ErrResourceLocked) {
				t.Fatal(i, err)
			}
		}
		if got := f.poll(t, f.pollInput(0)); got.Task != nil {
			t.Fatal(got)
		}
		first := f.poll(t, f.pollInput(2))
		if first.Task == nil || first.Task.SessionID != f.send.SessionID {
			t.Fatal(first)
		}
		var wg sync.WaitGroup
		polls := []wire.PollInput{f.pollInput(1, first.Task.TaskID), f.pollInput(1, first.Task.TaskID)}
		results := make([]wire.PollResult, len(polls))
		for i, p := range polls {
			wg.Go(func() {
				got, err := f.store.Poll(ctx, f.device, p)
				if err != nil {
					t.Error(err)
					return
				}
				results[i] = got
			})
		}
		wg.Wait()
		empty := 0
		if results[0].Task != nil {
			empty = 1
		}
		delivered := results[1-empty].Task
		if results[empty].Task != nil || delivered == nil || delivered.TaskID == first.Task.TaskID {
			t.Fatal("并发超过上限或重复领取")
		}
		active := f.machine(t).ActiveTasks
		running := 0
		for _, task := range active {
			if task.State == "running" {
				running++
			}
		}
		if running != 2 || len(active) != 16 {
			t.Fatal(running, len(active))
		}
		f.advance(t, first.Task.TaskID, 61*time.Second)
		if replay := f.poll(t, polls[empty]); replay.Task != nil || len(replay.Leases) != 0 {
			t.Fatal("重放空回执时领取了新任务", replay)
		}
		if got := f.poll(t, f.pollInput(1)); got.Task == nil || got.Task.TaskID == first.Task.TaskID {
			t.Fatal("已有空位时未交付下一个任务", got)
		}
	})
	t.Run("排队超时与启动批次接替", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		f.submit(t, f.send)
		f.advance(t, f.send.TaskID, 61*time.Second)
		if got := f.machine(t); !got.Online || len(got.ActiveTasks) != 0 {
			t.Fatal(got)
		}
		if got := f.submit(t, f.send); got.State != "failed" || got.LastSeq != 1 || got.Reason != "queue_timeout" {
			t.Fatal(got)
		}
		in := f.send
		in.TaskID = uuid.NewString()
		f.submit(t, in)
		wrong := f.device
		wrong.APIKeyID++
		if _, err := f.store.Poll(ctx, wrong, f.pollInput(1)); !errors.Is(err, ierr.ErrNoPermission) {
			t.Fatal(err)
		}
		p := f.pollInput(1)
		got := f.poll(t, p)
		if got.Task == nil || *got.Task != in {
			t.Fatal(got)
		}
		queued := in
		queued.TaskID, queued.Action, queued.SessionID = uuid.NewString(), "create", ""
		f.submit(t, queued)
		if err := f.client.HSet(ctx, dispatchPrefix+"machine:"+in.MachineID, "seen", 1).Err(); err != nil {
			t.Fatal(err)
		}
		old := wire.OfflineInput{BootID: f.reg.BootID}
		f.reg.BootID = uuid.NewString()
		if _, err := f.store.Register(ctx, f.device, f.reg); err != nil {
			t.Fatal(err)
		}
		if got := f.submit(t, in); got.State != "interrupted" {
			t.Fatal(got)
		}
		if got := f.submit(t, queued); got.State != "failed" {
			t.Fatal(got)
		}
		if _, err := f.store.Offline(ctx, f.device, old); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
		if _, err := f.store.Poll(ctx, f.device, p); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
		if got := f.machine(t); !got.Online || len(got.ActiveTasks) != 0 {
			t.Fatal(got)
		}
		in.TaskID = uuid.NewString()
		if _, err := f.store.Submit(ctx, f.owner, in); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
		f.catalog.BootID = f.reg.BootID
		f.publish(t)
		f.submit(t, in)
		p.BootID = f.reg.BootID
		if got := f.poll(t, p); got.Task == nil || *got.Task != in {
			t.Fatal(got)
		}
	})
	t.Run("无效身份与存储失效禁止接单", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		if _, err := f.store.Submit(ctx, port.Actor{}, f.send); !errors.Is(err, ierr.ErrUnauthorized) {
			t.Fatal(err)
		}
		for _, p := range []wire.PollInput{
			f.pollInput(-1), f.pollInput(3), f.pollInput(0, "invalid"), f.pollInput(0, f.send.TaskID, f.send.TaskID),
			{BootID: f.reg.BootID, PollID: "invalid"},
		} {
			if _, err := f.store.Poll(ctx, f.device, p); !errors.Is(err, ierr.ErrBadRequest) {
				t.Fatal(p, err)
			}
		}
		if err := f.client.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Submit(ctx, f.owner, f.send); !errors.Is(err, ierr.ErrInternal) {
			t.Fatal(err)
		}
	})
	t.Run("等待时入队与取消", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		got := f.waitingPoll(t, f.pollInput(1), func() { f.submit(t, f.send) })
		if got.Task == nil || *got.Task != f.send {
			t.Fatal(got)
		}
		timeout, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer stop()
		if _, err := f.store.Poll(timeout, f.device, f.pollInput(1)); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
	t.Run("已完成任务唤醒空轮询且重试不多取", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		p := f.pollInput(1, f.send.TaskID)
		got := f.waitingPoll(t, p, func() { f.ack(t, f.send.TaskID, eventFixture(t).Events...) })
		if got.Task != nil || len(got.Leases) != 0 || got.CatalogRevisions["codex"] != 13 {
			t.Fatal("终态未唤醒轮询", got)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		if got, err := f.store.Poll(ctx, f.device, f.pollInput(1, f.send.TaskID)); err != nil || len(got.Leases) != 0 {
			t.Fatal("已结束的任务不应占用轮询", got, err)
		}
		next := f.send
		next.TaskID = uuid.NewString()
		f.submit(t, next)
		if replay, err := f.store.Poll(ctx, f.device, p); err != nil || replay.Task != nil || len(replay.Leases) != 0 {
			t.Fatal("重发空回执时多取任务", replay, err)
		}
		f.deliver(t, next)
	})
}

func (f *dispatchFixture) waitingPoll(t *testing.T, p wire.PollInput, during func()) wire.PollResult {
	t.Helper()
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var got wire.PollResult
	var err error
	wg.Go(func() { got, err = f.store.Poll(ctx, f.device, p) })
	tick := time.Tick(10 * time.Millisecond)
	key := dispatchPrefix + "poll:" + f.device.MachineID + ":" + p.BootID + ":" + p.PollID
	for f.client.Exists(ctx, key).Val() == 0 {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick:
		}
	}
	during()
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if ttl := f.client.TTL(ctx, key).Val(); ttl < 119*time.Second || ttl > 120*time.Second {
		t.Fatal(ttl)
	}
	return got
}
