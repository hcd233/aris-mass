package agentconnection_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/redis/go-redis/v9"
)

func eventFixture(t *testing.T) wire.EventInput {
	t.Helper()
	raw, err := os.ReadFile("fixtures/requests/events.json")
	if err != nil {
		t.Fatal(err)
	}
	var in wire.EventInput
	if err := sonic.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func (f *dispatchFixture) deliver(t *testing.T, task wire.TaskInput) {
	t.Helper()
	f.submit(t, task)
	got, err := f.store.Poll(t.Context(), f.device, f.pollInput(1))
	if err != nil || got.Task == nil || *got.Task != task {
		t.Fatal(got, err)
	}
}

func (f *dispatchFixture) ack(t *testing.T, id string, batch ...wire.Event) wire.EventResult {
	t.Helper()
	in := wire.EventInput{BootID: f.reg.BootID, TaskID: id, Events: batch}
	out, err := f.store.Append(t.Context(), f.device, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *dispatchFixture) reject(t *testing.T, id string, batch ...wire.Event) {
	t.Helper()
	in := wire.EventInput{BootID: f.reg.BootID, TaskID: id, Events: batch}
	if out, err := f.store.Append(t.Context(), f.device, in); !errors.Is(err, ierr.ErrResourceLocked) {
		t.Fatalf("want 10009, got %v %v", out, err)
	}
}

func (f *dispatchFixture) visible(t *testing.T) wire.CatalogPage {
	t.Helper()
	h := f.machine(t).Harnesses[0]
	q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: h.Harness, CatalogID: h.CatalogID}
	page, err := f.store.Catalog(t.Context(), f.owner, q)
	if err != nil || page.Sessions == nil || len(page.Sessions) != h.SessionCount || page.CatalogID != h.CatalogID {
		t.Fatal(page, h, err)
	}
	return page
}

func TestAgentAppend(t *testing.T) {
	t.Parallel()
	t.Run("连续确认、重传和整批冲突", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		in := eventFixture(t)
		id, events := in.TaskID, in.Events
		f.submit(t, f.send)
		f.reject(t, id, events[0])
		f.deliver(t, f.send)
		wrong := f.device
		wrong.APIKeyID++
		if _, err := f.store.Append(ctx, wrong, in); !errors.Is(err, ierr.ErrNoPermission) {
			t.Fatal(err)
		}
		wrong = f.device
		wrong.UserID++
		if _, err := f.store.Append(ctx, wrong, in); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		old := in
		old.BootID = uuid.NewString()
		if _, err := f.store.Append(ctx, f.device, old); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
		f.advance(t, id, 45*time.Second)
		if got := f.ack(t, id, events[:3]...); got.AckSeq != 3 || got.State != "running" {
			t.Fatal(got)
		}
		f.advance(t, id, 20*time.Second)
		if got := f.ack(t, id, events[2:4]...); got.AckSeq != 4 {
			t.Fatal(got)
		}
		if got := f.ack(t, id, events[0]); got.AckSeq != 4 {
			t.Fatal(got)
		}
		changed := events[3]
		changed.Text += "x"
		f.reject(t, id, changed, events[4])
		bad := events[4]
		bad.Seq = 7
		fifth := events[3]
		fifth.Seq = 5
		f.reject(t, id, fifth, bad)
		bad.Seq = 6
		bad.SessionID = strings.Repeat("d", 64)
		f.reject(t, id, fifth, bad)
		f.reject(t, id, events[4], bad)
		if got := f.submit(t, f.send); got.LastSeq != 4 || got.State != "running" {
			t.Fatal(got)
		}
		for range 2 {
			if got := f.ack(t, id, events[3:]...); got.AckSeq != 5 || got.State != "succeeded" {
				t.Fatal(got)
			}
		}
		f.reject(t, id, bad)
		stream := dispatchPrefix + "events:" + id
		rows, err := f.client.XRange(ctx, stream, "-", "+").Result()
		if err != nil || len(rows) != 5 || rows[4].ID != "5-0" {
			t.Fatal(len(rows), err)
		}
		for i, r := range rows {
			var record wire.StreamEvent
			raw, ok := r.Values["data"].(string)
			if !ok || sonic.UnmarshalString(raw, &record) != nil || record.TaskID != id || record.Seq != int64(i+1) || record.Text != events[i].Text {
				t.Fatal(i, record)
			}
		}
		latest := dispatchPrefix + "latest:" + f.send.MachineID + ":codex:" + f.send.WorkspaceID + ":" + f.send.SessionID
		for _, key := range []string{stream, latest, dispatchPrefix + "task:" + id} {
			if ttl := f.client.TTL(ctx, key).Val(); ttl <= 23*time.Hour || ttl > 24*time.Hour {
				t.Fatal(key, ttl)
			}
		}
		if f.client.HExists(ctx, dispatchPrefix+"task:"+id, "input").Val() {
			t.Fatal("保留了投递正文")
		}
		if got, err := f.store.Poll(ctx, f.device, f.pollInput(0)); err != nil || got.CatalogRevisions["codex"] != 13 {
			t.Fatal(got, err)
		}
	})

	t.Run("错误的动作、内容和批次均不写入", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		in := eventFixture(t)
		id, events := in.TaskID, in.Events
		f.reject(t, id, events[0], wire.Event{Seq: 2, Type: "done", SessionID: f.send.SessionID})
		f.reject(t, id, wire.Event{Seq: 1, Type: "bound", SessionID: f.send.SessionID})
		many := make([]wire.Event, 65)
		copy(many, events[:2])
		for i := 2; i < len(many); i++ {
			many[i] = events[2]
			many[i].Seq = int64(i + 1)
		}
		long := events[2]
		long.Text = strings.Repeat("x", 256*1024)
		oversized := events[0]
		oversized.Messages = slices.Clone(oversized.Messages)
		oversized.Messages[0].Text = strings.Repeat("x", 128*1024)
		numerous := events[0]
		numerous.Messages = make([]wire.Message, 51)
		for i := range numerous.Messages {
			numerous.Messages[i] = events[0].Messages[0]
			numerous.Messages[i].MessageID = uuid.NewString()
		}
		wrongRole := events[0]
		wrongRole.Messages = slices.Clone(wrongRole.Messages)
		wrongRole.Messages[0].Role = "system"
		for _, batch := range [][]wire.Event{
			{}, many, {events[0], events[1], long}, {oversized}, {numerous}, {wrongRole},
			{{Seq: 1, Type: "history"}},
			{{Seq: 1, Type: "error", Reason: "stderr"}},
			{events[0], events[1], {Seq: 3, Type: "tool", ToolID: "t", Name: "read", Phase: "started", Text: "secret"}},
			{events[0], events[1], {Seq: 3, Type: "tool", ToolID: "t", Name: "read /tmp", Phase: "started"}},
			{events[0], events[1], {Seq: 3, Type: "tool", ToolID: "t", Name: "read", Phase: "unknown"}},
		} {
			in.Events = batch
			if _, err := f.store.Append(t.Context(), f.device, in); !errors.Is(err, ierr.ErrBadRequest) {
				t.Fatal(len(batch), err)
			}
		}
		if got := f.submit(t, f.send); got.LastSeq != 0 {
			t.Fatal(got)
		}
		good := wire.Event{Seq: 3, Type: "tool", ToolID: "t", Name: "read", Phase: "started"}
		stop := wire.Event{Seq: 4, Type: "error", Reason: "native_error"}
		if got := f.ack(t, id, events[0], events[1], good, stop); got.State != "failed" || got.AckSeq != 4 {
			t.Fatal(got)
		}
		if got := f.submit(t, f.send); got.Reason != "native_error" {
			t.Fatal(got)
		}
	})
	t.Run("回复不能复用用户消息的标识", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		in := eventFixture(t)
		id, events := in.TaskID, in.Events
		bad := events[2]
		bad.MessageID = events[1].MessageID
		f.reject(t, id, events[0], events[1], bad)
		if got := f.submit(t, f.send); got.LastSeq != 0 {
			t.Fatal(got)
		}
		f.ack(t, id, events[:2]...)
		f.reject(t, id, bad)
		bad.Seq = 4
		f.reject(t, id, events[1], events[2], bad)
		if got := f.submit(t, f.send); got.LastSeq != 2 {
			t.Fatal(got)
		}
		f.ack(t, id, events[1], events[2])
		next, done := events[3], events[4]
		next.Seq, next.MessageID, done.Seq = 5, "a2", 6
		for range 2 {
			if got := f.ack(t, id, events[2], events[3], next, done); got.State != "succeeded" || got.AckSeq != 6 {
				t.Fatal(got)
			}
		}
	})
	t.Run("过期与完成竞争只写一个终态", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		f.deliver(t, f.send)
		in := eventFixture(t)
		f.ack(t, in.TaskID, in.Events[:4]...)
		in.Events = in.Events[4:]
		f.advance(t, in.TaskID, 61*time.Second)
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := f.store.Append(ctx, f.device, in); !errors.Is(err, ierr.ErrResourceLocked) {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := f.store.Machines(ctx, f.owner); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		if got := f.submit(t, f.send); got.State != "interrupted" || got.LastSeq != 5 {
			t.Fatal(got)
		}
		if f.client.XLen(ctx, dispatchPrefix+"events:"+in.TaskID).Val() != 5 {
			t.Fatal("事件数错误")
		}
	})
	t.Run("绑定后互斥并发布新会话", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		task := f.send
		task.Action, task.SessionID = "create", ""
		f.deliver(t, task)
		id := task.TaskID
		session := strings.Repeat("d", 64)
		user := eventFixture(t).Events[1]
		user.Seq = 1
		done := wire.Event{Seq: 2, Type: "done", SessionID: session}
		f.reject(t, id, user, done)
		bound := wire.Event{Seq: 2, Type: "bound", SessionID: session, Title: "新会话"}
		wrong := done
		wrong.Seq, wrong.SessionID = 3, f.send.SessionID
		f.reject(t, id, user, bound, wrong)
		suffix := task.MachineID + ":codex:" + task.WorkspaceID + ":" + session
		latest := dispatchPrefix + "latest:" + suffix
		lock := dispatchPrefix + "lock:" + suffix
		if f.client.Exists(ctx, latest, lock).Val() != 0 {
			t.Fatal("冲突批次提前绑定")
		}
		if got := f.ack(t, id, user, bound); got.AckSeq != 2 {
			t.Fatal(got)
		}
		if f.client.Get(ctx, latest).Val() != id || f.client.Get(ctx, lock).Val() != id {
			t.Fatal("未绑定新目标")
		}
		if got := f.submit(t, task); got.SessionID != session {
			t.Fatal(got)
		}
		competing := f.send
		competing.TaskID, competing.SessionID = uuid.NewString(), session
		if _, err := f.store.Submit(ctx, f.owner, competing); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("已绑定的新会话应返回占用状态", err)
		}
		done.Seq = 3
		if got := f.ack(t, id, bound, done); got.State != "succeeded" {
			t.Fatal(got)
		}
		page := f.visible(t)
		if len(page.Sessions) != 2 || page.Sessions[1].SessionID != session || page.Sessions[1].Title != "新会话" ||
			page.Sessions[1].Capabilities == nil || page.Sessions[1].UpdatedAt.IsZero() {
			t.Fatal(page)
		}
		if f.client.Get(ctx, latest).Val() != id || f.client.Exists(ctx, lock).Val() != 0 {
			t.Fatal("终态索引错误")
		}
		f.catalog.BaseRevision++
		f.publish(t)
		if got := f.visible(t); len(got.Sessions) != 1 {
			t.Fatal(got)
		}
	})
	for _, same := range []bool{true, false} {
		name := "迟到绑定不能恢复已归档的目标和正文"
		if !same {
			name = "归档不阻止另一个新会话绑定"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDispatch(t)
			ctx := t.Context()
			s := f.catalog.Sessions[0]
			f.catalog.Sessions = []wire.Session{}
			f.publish(t)
			create := f.send
			create.Action, create.SessionID = "create", ""
			f.deliver(t, create)
			events := eventFixture(t).Events
			user, delta := events[1], events[2]
			user.Seq, delta.Seq = 1, 2
			f.ack(t, create.TaskID, user, delta)
			f.catalog.Sessions = []wire.Session{s}
			f.publish(t)
			archive := f.send
			archive.TaskID, archive.Action, archive.Text = uuid.NewString(), "archive", ""
			f.deliver(t, archive)
			done := wire.Event{Seq: 1, Type: "done", SessionID: s.SessionID}
			f.ack(t, archive.TaskID, done)
			bound := wire.Event{Seq: 3, Type: "bound", SessionID: s.SessionID}
			done.Seq = 4
			if !same {
				bound.SessionID = strings.Repeat("d", 64)
				done.SessionID = bound.SessionID
				if got := f.ack(t, create.TaskID, bound, done); got.State != "succeeded" {
					t.Fatal(got)
				}
				return
			}
			f.reject(t, create.TaskID, delta, bound, done)
			if page := f.visible(t); len(page.Sessions) != 0 {
				t.Fatal(page)
			}
			suffix := f.device.MachineID + ":codex:" + s.WorkspaceID + ":" + s.SessionID
			keys := []string{dispatchPrefix + "lock:" + suffix, dispatchPrefix + "latest:" + suffix,
				dispatchPrefix + "sessionTasks:" + suffix, dispatchPrefix + "events:" + create.TaskID}
			if n, err := f.client.Exists(ctx, keys...).Result(); err != nil || n != 0 {
				t.Fatal(n, err)
			}
			if got := f.submit(t, create); got.State != "failed" || got.Reason != "target_changed" || got.SessionID != "" {
				t.Fatal(got)
			}
			old := wire.EventInput{TaskID: create.TaskID, BootID: f.reg.BootID, Events: []wire.Event{user, delta}}
			if _, err := f.store.Append(ctx, f.device, old); !errors.Is(err, ierr.ErrDataNotExists) {
				t.Fatal("已撤销的回放仍可访问", err)
			}
			if got, err := f.store.Poll(ctx, f.device, f.pollInput(0)); err != nil || got.CatalogRevisions["codex"] != 13 {
				t.Fatal(got, err)
			}
		})
	}
	t.Run("改名和归档阻止旧扫描，撤销旧回放", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		events := eventFixture(t).Events
		f.deliver(t, f.send)
		f.ack(t, f.send.TaskID, events...)
		f.catalog.BaseRevision++
		task := f.send
		task.Action, task.TaskID, task.Text = "history", uuid.NewString(), ""
		f.deliver(t, task)
		history := task.TaskID
		done := wire.Event{Seq: 2, Type: "done", SessionID: task.SessionID}
		f.reject(t, history, wire.Event{Seq: 1, Type: "done", SessionID: task.SessionID})
		f.ack(t, history, events[0], done)
		if ttl := f.client.TTL(ctx, dispatchPrefix+"events:"+history).Val(); ttl <= 9*time.Minute || ttl > 10*time.Minute {
			t.Fatal(ttl)
		}
		// 超过单次清理数量，确保后续批次也会移除。
		streams := []string{dispatchPrefix + "events:" + history, dispatchPrefix + "events:" + f.send.TaskID}
		for range 64 {
			task.TaskID = uuid.NewString()
			f.deliver(t, task)
			f.ack(t, task.TaskID, events[0], done)
			streams = append(streams, dispatchPrefix+"events:"+task.TaskID)
		}
		latest := dispatchPrefix + "latest:" + task.MachineID + ":codex:" + task.WorkspaceID + ":" + task.SessionID
		if f.client.Get(ctx, latest).Val() != f.send.TaskID {
			t.Fatal("history 更改了 latest")
		}
		for _, action := range []string{"rename", "archive"} {
			page := f.visible(t)
			f.catalog.Generation++
			first := f.catalog
			first.Parts = 2
			first.Sessions = []wire.Session{}
			last := f.catalog
			last.Part, last.Parts = 1, 2
			last.Workspaces = []wire.Workspace{}
			if out, err := f.store.Report(ctx, f.device, first); err != nil || out.Committed {
				t.Fatal(out, err)
			}
			task.Action, task.TaskID, task.Title = action, uuid.NewString(), ""
			if action == "rename" {
				task.Title = "新名"
			}
			f.deliver(t, task)
			f.reject(t, task.TaskID, events[0])
			done.Seq, done.Title = 1, task.Title
			for range 2 {
				if got := f.ack(t, task.TaskID, done); got.State != "succeeded" || got.AckSeq != 1 {
					t.Fatal(got)
				}
			}
			if _, err := f.store.Report(ctx, f.device, last); !errors.Is(err, ierr.ErrResourceLocked) {
				t.Fatal(err)
			}
			f.catalog.BaseRevision++
			if p, err := f.store.Poll(ctx, f.device, f.pollInput(0)); err != nil || p.CatalogRevisions["codex"] != f.catalog.BaseRevision {
				t.Fatal(p, err)
			}
			old := wire.CatalogQuery{MachineID: task.MachineID, Harness: task.Harness, CatalogID: page.CatalogID}
			if _, err := f.store.Catalog(ctx, f.owner, old); !errors.Is(err, ierr.ErrResourceLocked) {
				t.Fatal(err)
			}
			visible := f.visible(t)
			if action == "rename" {
				if len(visible.Sessions) != 1 || visible.Sessions[0].Title != "新名" || f.client.Get(ctx, latest).Val() != f.send.TaskID {
					t.Fatal(visible)
				}
			} else if len(visible.Sessions) != 0 {
				t.Fatal(visible)
			}
		}
		if n := f.client.Exists(ctx, append(streams, latest)...).Val(); n != 0 {
			t.Fatal(n)
		}
		if _, err := f.store.Append(ctx, f.device, eventFixture(t)); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal("归档后仍可确认旧任务的正文", err)
		}
		if got := f.submit(t, task); got.State != "succeeded" {
			t.Fatal(got)
		}
		rows, err := f.client.XRange(ctx, dispatchPrefix+"events:"+task.TaskID, "-", "+").Result()
		if err != nil || len(rows) != 1 || strings.Contains(rows[0].Values["data"].(string), "text") {
			t.Fatal(rows, err)
		}
		task.TaskID = uuid.NewString()
		if _, err := f.store.Submit(ctx, f.owner, task); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
	})
	t.Run("不同会话并发改名保留同页的全部修改", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		first := f.catalog
		first.Generation++
		first.Parts, first.Sessions = 2, []wire.Session{}
		last := first
		last.Part, last.Workspaces = 1, []wire.Workspace{}
		other := f.catalog.Sessions[0]
		other.SessionID = strings.Repeat("d", 64)
		last.Sessions = []wire.Session{f.catalog.Sessions[0], other}
		if _, err := f.store.Report(ctx, f.device, first); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Report(ctx, f.device, last); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, s := range last.Sessions {
			task := f.send
			task.TaskID, task.Action, task.Text = uuid.NewString(), "rename", ""
			task.SessionID, task.Title = s.SessionID, s.SessionID[:1]
			f.deliver(t, task)
			wg.Go(func() {
				<-start
				done := wire.Event{Seq: 1, Type: "done", SessionID: task.SessionID}
				in := wire.EventInput{BootID: f.reg.BootID, TaskID: task.TaskID, Events: []wire.Event{done}}
				if got, err := f.store.Append(ctx, f.device, in); err != nil || got.State != "succeeded" {
					t.Error(got, err)
				}
			})
		}
		close(start)
		wg.Wait()
		h := f.machine(t).Harnesses[0]
		q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: "codex", CatalogID: h.CatalogID, Part: 1}
		page, err := f.store.Catalog(ctx, f.owner, q)
		if err != nil || len(page.Sessions) != 2 || page.Sessions[0].Title != "b" || page.Sessions[1].Title != "d" {
			t.Fatal(err, page)
		}
		if p, err := f.store.Poll(ctx, f.device, f.pollInput(0)); err != nil || p.CatalogRevisions["codex"] != 14 {
			t.Fatal(p, err)
		}
	})
	t.Run("没有成功清单时保留最新异常状态", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.catalog.Harness, f.catalog.BaseRevision, f.catalog.Status = "pi", 0, "degraded"
		f.catalog.Workspaces = []wire.Workspace{}
		f.catalog.Sessions = []wire.Session{}
		f.publish(t)
		f.catalog.Status, f.catalog.Version, f.catalog.Capabilities = "missing", "", []string{}
		f.publish(t)
		if h := f.machine(t).Harnesses[1]; h.Status != "missing" || h.Version != "" || len(h.Capabilities) != 0 || h.Capabilities == nil {
			t.Fatal(h)
		}
	})
	for _, limit := range []string{"记录数", "字节数"} {
		t.Run(limit+"越限保留唯一终态", func(t *testing.T) {
			t.Parallel()
			f := newDispatch(t)
			ctx := t.Context()
			f.deliver(t, f.send)
			in := eventFixture(t)
			f.ack(t, in.TaskID, in.Events[:2]...)
			next := int64(3)
			delta := in.Events[2]
			if limit == "字节数" {
				delta.Text = strings.Repeat("a", 250*1024)
			}
			var batch []wire.Event
			for next <= 16385 {
				batch = []wire.Event{}
				size := 64
				if limit == "字节数" {
					size = 1
				}
				for range size {
					delta.Seq = next
					batch = append(batch, delta)
					next++
				}
				got := f.ack(t, in.TaskID, batch...)
				if got.State == "failed" {
					break
				}
			}
			want := int64(16385)
			if limit == "字节数" {
				want = 35
			}
			if got := f.submit(t, f.send); got.State != "failed" || got.Reason != "output_limit" || got.LastSeq != want {
				t.Fatal(got)
			}
			if got := f.ack(t, in.TaskID, batch...); got.AckSeq != want || got.State != "failed" {
				t.Fatal(got)
			}
			if n := f.client.XLen(ctx, dispatchPrefix+"events:"+in.TaskID).Val(); n != want {
				t.Fatal(n)
			}
		})
	}
	t.Run("用户预算到期后释放且不驱逐活动任务", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		f.deliver(t, f.send)
		in := eventFixture(t)
		usage := dispatchPrefix + "usage"
		expiry := dispatchPrefix + "usageExpiry"
		retained := (64 << 20) - 1
		prior := uuid.NewString()
		if err := f.client.HSet(ctx, usage, prior, retained, "total", retained).Err(); err != nil {
			t.Fatal(err)
		}
		if err := f.client.ZAdd(ctx, expiry, redis.Z{Member: prior, Score: 1e15}).Err(); err != nil {
			t.Fatal(err)
		}
		f.ack(t, in.TaskID, in.Events[:2]...)
		create := f.send
		create.TaskID, create.SessionID, create.Action = uuid.NewString(), "", "create"
		if _, err := f.store.Submit(ctx, f.owner, create); !errors.Is(err, ierr.ErrTooManyRequests) {
			t.Fatal(err)
		}
		if got := f.ack(t, in.TaskID, in.Events[2:]...); got.State != "succeeded" {
			t.Fatal(got)
		}
		if err := f.client.ZAdd(ctx, expiry, redis.Z{Member: prior, Score: 1}).Err(); err != nil {
			t.Fatal(err)
		}
		if got := f.submit(t, create); got.State != "queued" {
			t.Fatal(got)
		}
	})
}
