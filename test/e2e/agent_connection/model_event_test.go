package agentconnection_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/redis/go-redis/v9"
)

func TestAgentModelPreferences(t *testing.T) {
	t.Parallel()
	f := modelDispatch(t)
	session := f.catalog.Sessions[0]
	f.catalog.Sessions = []wire.Session{}
	f.publish(t)
	check := func(key, effort string, follow bool) {
		t.Helper()
		page := f.visible(t)
		if len(page.Sessions) != 1 || page.Sessions[0].SessionID != session.SessionID {
			t.Fatal(page)
		}
		got := page.Sessions[0]
		if got.ModelKey != key || got.Effort != effort || got.FollowNative != follow {
			t.Fatalf("want %q %q follow=%v, got %+v", key, effort, follow, got)
		}
	}
	create := f.send
	create.Action, create.SessionID, create.ModelKey, create.Effort = "create", "", "A", ""
	f.deliver(t, create)
	events := eventFixture(t).Events
	user := events[1]
	user.Seq = 1
	bound := wire.Event{Seq: 2, Type: "bound", SessionID: session.SessionID}
	f.ack(t, create.TaskID, user, bound)
	if len(f.visible(t).Sessions) != 0 {
		t.Fatal("终态前发布选择")
	}
	done := wire.Event{Seq: 3, Type: "done", SessionID: session.SessionID}
	f.ack(t, create.TaskID, done)
	check("A", "", false)
	f.catalog.BaseRevision++
	f.catalog.Sessions = []wire.Session{session}
	f.publish(t)
	check("A", "", false)

	f.send.TaskID = uuid.NewString()
	f.deliver(t, f.send)
	done.RoutedModel = "C"
	for range 2 {
		f.ack(t, f.send.TaskID, events[0], events[1], done)
	}
	check("B", "high", false)
	rows, err := f.store.Read(t.Context(), f.owner, wire.StreamQuery{ID: f.send.TaskID, After: 2})
	if err != nil || len(rows) != 1 || rows[0].RoutedModel != "C" {
		t.Fatal(rows, err)
	}
	f.catalog.BaseRevision++
	f.catalog.Models = append(f.catalog.Models, wire.ModelOption{Key: "C", Name: "C", Efforts: []string{}})
	f.catalog.Sessions[0].ModelKey = "C"
	f.publish(t)
	check("B", "high", false)
	failed := f.send
	failed.TaskID, failed.ModelKey, failed.Effort = uuid.NewString(), "A", ""
	f.deliver(t, failed)
	f.ack(t, failed.TaskID, wire.Event{Seq: 1, Type: "error", Reason: "native_error", RoutedModel: "C"})
	check("B", "high", false)
	f.catalog.Models = modelOptions()[:1]
	f.catalog.Sessions[0].ModelKey = ""
	f.publish(t)
	check("B", "high", false)
	follow := f.send
	follow.TaskID = uuid.NewString()
	f.rejectSelection(t, follow)
	follow.ModelKey, follow.Effort, follow.FollowNative = "", "", true
	f.deliver(t, follow)
	done.RoutedModel = ""
	f.ack(t, follow.TaskID, events[0], events[1], done)
	check("", "", true)
	f.catalog.BaseRevision++
	f.catalog.Sessions[0].ModelKey = "A"
	f.publish(t)
	check("", "", true)
	archive := follow
	archive.Action, archive.Text, archive.TaskID, archive.FollowNative = "archive", "", uuid.NewString(), false
	f.deliver(t, archive)
	done.Seq = 1
	f.ack(t, archive.TaskID, done)
	if len(f.visible(t).Sessions) != 0 {
		t.Fatal("归档后保留了会话")
	}
	f.catalog.BaseRevision++
	f.publish(t)
	check("A", "", false)
}

func TestAgentNativeEffort(t *testing.T) {
	t.Parallel()
	f := modelDispatch(t)
	f.catalog.Models[1].DefaultEffort = ""
	f.catalog.Sessions[0].ModelKey = "B"
	f.publish(t)
	check := func(want bool) {
		t.Helper()
		session := f.visible(t).Sessions[0]
		marked := strings.Contains(string(agentJSON(t, session)), `"nativeEffort":true`)
		if marked != want || marked && (session.ModelKey != "B" || session.Effort != "" || session.FollowNative) {
			t.Errorf("本机决定档位标记错误，期望 %v，得到 %+v", want, session)
		}
	}
	check(false) // 同样只知道 B，原生历史未确认档位。
	request := f.send
	for _, effort := range []string{"", "high", "", "follow"} {
		request.TaskID = uuid.NewString()
		request.Effort = effort
		if effort == "follow" {
			request.ModelKey, request.Effort, request.FollowNative = "", "", true
		}
		f.deliver(t, request)
		f.ack(t, request.TaskID, eventFixture(t).Events...)
		check(effort == "")
		f.catalog.BaseRevision++
		f.catalog.Sessions[0].ModelKey = "A"
		f.publish(t)
		check(effort == "")
		if effort == "" {
			forged := f.catalog
			forged.Generation++
			forged.Sessions = f.visible(t).Sessions
			if _, err := f.store.Report(t.Context(), f.device, forged); !errors.Is(err, ierr.ErrBadRequest) {
				t.Error("CLI 不可回传服务端确认标记", err)
			}
		}
	}
}

func TestAgentModelMissingSession(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"完成前", "完成后"} {
		t.Run(when+"重扫暂缺会话", func(t *testing.T) {
			t.Parallel()
			f := modelDispatch(t)
			f.deliver(t, f.send)
			session := f.catalog.Sessions[0]
			f.catalog.Sessions = []wire.Session{}
			if when == "完成前" {
				f.publish(t)
			}
			events := eventFixture(t).Events
			events[4].RoutedModel = "C"
			if got := f.ack(t, f.send.TaskID, events...); got.State != "succeeded" {
				t.Fatal(got)
			}
			f.catalog.BaseRevision++
			if when == "完成后" {
				f.publish(t)
			}
			if len(f.visible(t).Sessions) != 0 {
				t.Fatal("send 复活了暂缺的会话")
			}
			session.ModelKey = "C"
			f.catalog.Models = append(f.catalog.Models, wire.ModelOption{Key: "C", Name: "C", Efforts: []string{}})
			f.catalog.Sessions = []wire.Session{session}
			f.publish(t)
			if got := f.visible(t).Sessions[0]; got.ModelKey != "B" || got.Effort != "high" || got.FollowNative {
				t.Fatalf("暂缺后偏好丢失: model=%q effort=%q", got.ModelKey, got.Effort)
			}
			// 模拟设备记录到期。旧目录键仍在时也不能从中恢复偏好。
			if err := f.client.Del(t.Context(), dispatchPrefix+"machine:"+f.device.MachineID).Err(); err != nil {
				t.Fatal(err)
			}
			f.reg.BootID = uuid.NewString()
			if _, err := f.store.Register(t.Context(), f.device, f.reg); err != nil {
				t.Fatal(err)
			}
			f.catalog.BootID, f.catalog.BaseRevision = f.reg.BootID, 0
			f.publish(t)
			if got := f.visible(t).Sessions[0]; got.ModelKey != "C" || got.Effort != "" {
				t.Fatal("设备到期后恢复了旧偏好", got)
			}
		})
	}
}

func TestAgentModelBoundRescanOverflow(t *testing.T) {
	t.Parallel()
	for _, concurrent := range []bool{false, true} {
		t.Run("并发改名="+strconv.FormatBool(concurrent), func(t *testing.T) {
			t.Parallel()
			checkBoundRescanOverflow(t, concurrent)
		})
	}
}

func checkBoundRescanOverflow(t *testing.T, concurrent bool) {
	t.Helper()
	f := modelDispatch(t)
	session := f.catalog.Sessions[0]
	f.catalog.Sessions = []wire.Session{}
	f.publish(t)
	create := f.send
	create.Action, create.SessionID = "create", ""
	f.deliver(t, create)
	user := eventFixture(t).Events[1]
	user.Seq = 1
	bound := wire.Event{Seq: 2, Type: "bound", SessionID: session.SessionID}
	f.ack(t, create.TaskID, user, bound)

	// bound 后扫描可能先于 done 收录该行。扩容时只迁移目标，不能复制或改写其他会话。
	session.Title = "x"
	other := session
	other.SessionID = strings.Repeat("d", 64)
	first := f.catalog
	first.Generation++
	first.Parts, first.Sessions = 2, []wire.Session{session, other}
	first.Workspaces[0].Path += strings.Repeat("x", (256<<10)-len(agentJSON(t, first)))
	last := first
	last.Part, last.Workspaces, last.Sessions, last.Models = 1, []wire.Workspace{}, []wire.Session{}, nil
	for _, in := range []wire.ReportInput{first, last} {
		if out, err := f.store.Report(t.Context(), f.device, in); err != nil || out.Committed != (in.Part == 1) {
			t.Fatal(out, err)
		}
	}
	old := f.machine(t).Harnesses[0].CatalogID
	if concurrent {
		rename := f.send
		rename.Action, rename.Text, rename.Title = "rename", "", "z"
		rename.TaskID, rename.SessionID = uuid.NewString(), other.SessionID
		rename.ModelKey, rename.Effort = "", ""
		f.deliver(t, rename)
		other.Title = rename.Title
		// 在读到目标页但尚未获取其余页时，另一任务先完成单页修改，旧键已被 RENAME。
		var changed bool
		f.client.AddHook(afterRedisCommand(func(_ context.Context, cmd redis.Cmder, _ redis.ProcessHook) error {
			if !changed && (cmd.Name() == "evalsha" || cmd.Name() == "eval") {
				changed = true
				f.ack(t, rename.TaskID, wire.Event{Seq: 1, Type: "done", SessionID: other.SessionID})
			}
			return nil
		}))
	}
	done := wire.Event{Seq: 3, Type: "done", SessionID: session.SessionID, Title: strings.Repeat("界", 120)}
	for range 2 {
		if got := f.ack(t, create.TaskID, done); got.State != "succeeded" || got.AckSeq != 3 {
			t.Fatal(got)
		}
	}

	f.checkRelocatedSession(t, old, other, done.Title)
	// 再次按会话索引提交并修改标题，验证新页码已参与后续的单页补丁。
	f.send.TaskID = uuid.NewString()
	f.deliver(t, f.send)
	events := eventFixture(t).Events
	f.ack(t, f.send.TaskID, events...)
	f.checkRelocatedSession(t, old, other, events[4].Title)
}

func (f *dispatchFixture) checkRelocatedSession(t *testing.T, old string, other wire.Session, title string) {
	t.Helper()
	h := f.machine(t).Harnesses[0]
	if h.CatalogID == old || h.Parts != 2 || h.SessionCount != 2 {
		t.Fatal(h)
	}
	for i := range h.Parts {
		q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: h.Harness, CatalogID: h.CatalogID, Part: i}
		page, err := f.store.Catalog(t.Context(), f.owner, q)
		if err != nil || page.Parts != 2 || len(page.Sessions) != 1 || len(agentJSON(t, page)) > 256<<10 {
			t.Fatal(i, err)
		}
		item := page.Sessions[0]
		if i == 0 && (item.SessionID != other.SessionID || item.Title != other.Title || len(page.Models) != 2) {
			t.Fatal("原页被误改", item)
		}
		if i == 1 && (item.SessionID != f.send.SessionID || item.Title != title || item.ModelKey != "B" || item.Effort != "high") {
			t.Fatal("迁移后的会话内容或索引错误", item)
		}
	}
}

func TestAgentModelFullPage(t *testing.T) {
	t.Parallel()
	for _, where := range []string{"复用其他页", "按需加页"} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			f := modelDispatch(t)
			first := f.catalog
			first.Generation++
			first.Sessions = []wire.Session{}
			if where == "复用其他页" {
				first.Parts = 2
			}
			first.Workspaces[0].Path += strings.Repeat("x", (256<<10)-len(agentJSON(t, first)))
			if n := len(agentJSON(t, first)); n != 256<<10 {
				t.Fatal(n)
			}
			if _, err := f.store.Report(t.Context(), f.device, first); err != nil {
				t.Fatal(err)
			}
			if first.Parts == 2 {
				last := first
				last.Part, last.Workspaces, last.Models = 1, []wire.Workspace{}, nil
				if _, err := f.store.Report(t.Context(), f.device, last); err != nil {
					t.Fatal(err)
				}
			}
			create := f.send
			create.Action, create.SessionID = "create", ""
			f.deliver(t, create)
			user := eventFixture(t).Events[1]
			user.Seq = 1
			bound := wire.Event{Seq: 2, Type: "bound", SessionID: f.send.SessionID}
			done := wire.Event{Seq: 3, Type: "done", SessionID: f.send.SessionID}
			for range 2 {
				if got := f.ack(t, create.TaskID, user, bound, done); got.State != "succeeded" || got.AckSeq != 3 {
					t.Fatal(got)
				}
			}
			h := f.machine(t).Harnesses[0]
			if h.Parts != 2 || h.SessionCount != 1 {
				t.Fatal(h)
			}
			for i := range h.Parts {
				q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: h.Harness, CatalogID: h.CatalogID, Part: i}
				page, err := f.store.Catalog(t.Context(), f.owner, q)
				if err != nil || page.Part != i || page.Parts != h.Parts || !page.ModelSelection || len(agentJSON(t, page)) > 256<<10 {
					t.Fatal(i, err)
				}
				if i == 0 && (len(page.Models) != 2 || len(page.Sessions) != 0 || page.Workspaces[0].Path != first.Workspaces[0].Path) {
					t.Fatal("原页内容发生改变")
				}
				if i == 1 && (len(page.Sessions) != 1 || page.Sessions[0].SessionID != f.send.SessionID || page.Sessions[0].ModelKey != "B") {
					t.Fatal("新增会话未落到有空间的页")
				}
			}
		})
	}
}

func TestAgentModelRescan(t *testing.T) {
	t.Parallel()
	f := modelDispatch(t)
	ctx := t.Context()
	old := f.send
	old.ModelKey, old.Effort = "", ""
	f.catalog.Sessions[0].ModelKey = "B"
	f.publish(t)
	f.rejectSelection(t, old) // 支持档位、但原生会话没有可靠的强度。
	f.deliver(t, f.send)
	f.ack(t, f.send.TaskID, eventFixture(t).Events...)
	f.catalog.BaseRevision++
	f.catalog.Generation++
	first := f.catalog
	first.Parts, first.Sessions = 2, []wire.Session{}
	last := f.catalog
	last.Part, last.Parts, last.Workspaces, last.Models = 1, 2, []wire.Workspace{}, nil
	last.Sessions[0].ModelKey = "A"
	for _, page := range []wire.ReportInput{first, last} {
		if out, err := f.store.Report(ctx, f.device, page); err != nil || out.Committed != (page.Part == 1) {
			t.Fatal(out, err)
		}
	}
	old.TaskID = uuid.NewString()
	f.submit(t, old)
	want := old
	want.ModelKey, want.Effort = "B", "high"
	poll := f.pollInput(1)
	for range 2 {
		out, err := f.store.Poll(ctx, f.device, poll)
		if err != nil || out.Task == nil || *out.Task != want || len(out.Leases) != 1 {
			t.Fatal("旧请求必须把已确认的 B/high 交付给原生进程，重复 Poll 保持相同设置", err)
		}
	}
	f.ack(t, old.TaskID, eventFixture(t).Events...)
	h := f.machine(t).Harnesses[0]
	q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: "codex", CatalogID: h.CatalogID, Part: 1}
	page, err := f.store.Catalog(ctx, f.owner, q)
	if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ModelKey != "B" || page.Sessions[0].Effort != "high" {
		t.Fatal(page, err)
	}
	f.catalog.BaseRevision++
	f.catalog.Models = modelOptions()[:1]
	f.publish(t)
	old.TaskID = uuid.NewString()
	f.rejectSelection(t, old) // 旧任务不能用缺省设置绕过已失效的 B。
	newWorkspace := strings.Repeat("d", 64)
	f.catalog.Workspaces[0].WorkspaceID, f.catalog.Sessions[0].WorkspaceID = newWorkspace, newWorkspace
	f.publish(t)
	if got := f.visible(t).Sessions[0]; got.ModelKey != "A" || got.Effort != "" {
		t.Fatal("选项串到另一个工作区", got)
	}
}

func TestAgentModelEvents(t *testing.T) {
	t.Parallel()
	events := eventFixture(t).Events
	part := wire.Event{Seq: 3, Type: "part", MessageID: "a", Op: "append", Part: &wire.Part{ID: "p", Type: "text", Text: "ok"}}
	history := events[0]
	history.Messages = []wire.Message{{
		MessageID: "previous", Role: "assistant", CreatedAt: *events[1].CreatedAt, Parts: []wire.Part{*part.Part},
	}}
	t.Run("v1 不能写新块、结构化历史或改派", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		f.deliver(t, f.send)
		for _, batch := range [][]wire.Event{
			{events[0], events[1], part}, {history}, {{Seq: 1, Type: "error", Reason: "native_error", RoutedModel: "C"}},
		} {
			in := wire.EventInput{BootID: f.reg.BootID, TaskID: f.send.TaskID, Events: batch}
			if _, err := f.store.Append(t.Context(), f.device, in); err == nil {
				t.Fatal("v1 接收了 v2 内容")
			}
		}
		if got := f.submit(t, f.send); got.LastSeq != 0 {
			t.Fatal(got)
		}
		f.ack(t, f.send.TaskID, events...)
	})
	t.Run("只有生成任务终态允许改派", func(t *testing.T) {
		t.Parallel()
		f := modelDispatch(t)
		task := f.send
		task.Action, task.Text, task.ModelKey, task.Effort = "history", "", "", ""
		f.deliver(t, task)
		done := wire.Event{Seq: 2, Type: "done", SessionID: task.SessionID, RoutedModel: "C"}
		f.reject(t, task.TaskID, history, done)
		done.RoutedModel = ""
		f.ack(t, task.TaskID, history, done)
	})
	t.Run("助手块只在用户之后终态之前且标识不能混用", func(t *testing.T) {
		t.Parallel()
		f := modelDispatch(t)
		f.deliver(t, f.send)
		bad := part
		bad.Seq = 2
		f.reject(t, f.send.TaskID, history, bad)
		bad.Seq, bad.MessageID = 3, events[1].MessageID
		f.reject(t, f.send.TaskID, history, events[1], bad)
		f.ack(t, f.send.TaskID, history, events[1], part)
		bad = part
		bad.Seq, bad.Part = 4, &wire.Part{ID: "p", Type: "reasoning", Text: "new"}
		f.reject(t, f.send.TaskID, bad)
		tool := wire.Event{Seq: 4, Type: "part", Op: "put", MessageID: "a", Part: &wire.Part{
			ID: "use", Type: "tool", CallID: "one", Name: "read", Phase: "started",
		}}
		f.ack(t, f.send.TaskID, tool)
		tool.Seq, tool.Part.Phase, tool.Part.CallID = 5, "finished", "two"
		f.reject(t, f.send.TaskID, tool)
		tool.Part.CallID = "one"
		f.ack(t, f.send.TaskID, tool)
		done := wire.Event{Seq: 6, Type: "done", SessionID: f.send.SessionID}
		bad.Seq = 7
		f.reject(t, f.send.TaskID, done, bad)
		f.ack(t, f.send.TaskID, done)
		f.reject(t, f.send.TaskID, bad)
	})
}

func TestAgentDeltaIdentity(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"delta", "reasoning"} {
		for _, split := range []bool{false, true} {
			t.Run(first+"/split="+strconv.FormatBool(split), func(t *testing.T) {
				t.Parallel()
				f := modelDispatch(t)
				id := f.send.TaskID
				f.deliver(t, f.send)
				batch := eventFixture(t).Events
				delta := batch[2]
				part := wire.Event{Type: "part", MessageID: delta.MessageID, Op: "append", Part: &wire.Part{
					ID: delta.MessageID, Type: "reasoning", Text: "摘要",
				}}
				batch[3] = part
				if first == "reasoning" {
					batch[2], batch[3] = batch[3], batch[2]
				}
				batch[2].Seq, batch[3].Seq = 3, 4
				start := 0
				if split {
					start = 3
					f.ack(t, id, batch[:start]...)
				}
				f.reject(t, id, batch[start:]...)
				if got := f.submit(t, f.send); got.LastSeq != int64(start) || got.State != "running" {
					t.Fatal("冲突批次不可部分写入", got)
				}
				if split && first == "reasoning" {
					batch[3].MessageID = "other"
				} else {
					part.Part.Type = "text"
				}
				if got := f.ack(t, id, batch...); got.AckSeq != 5 || got.State != "succeeded" {
					t.Fatal("同键文本混合增量或不同消息不应冲突", got)
				}
			})
		}
	}
}

func TestAgentModelReasoningLimit(t *testing.T) {
	t.Parallel()
	f := modelDispatch(t)
	f.deliver(t, f.send)
	ctx, id := t.Context(), f.send.TaskID
	f.ack(t, id, eventFixture(t).Events[:2]...)
	chunk := func(seq int64, op, text string) wire.Event {
		return wire.Event{Seq: seq, Type: "part", MessageID: "a:b", Op: op, Part: &wire.Part{ID: "c", Type: "reasoning", Text: text}}
	}
	invalid := func(batch ...wire.Event) {
		t.Helper()
		in := wire.EventInput{BootID: f.reg.BootID, TaskID: id, Events: batch}
		if _, err := f.store.Append(ctx, f.device, in); !errors.Is(err, ierr.ErrBadRequest) {
			t.Fatalf("跨批超限未拒绝: %v", err)
		}
	}
	first := chunk(3, "append", strings.Repeat("x", 16380))
	f.ack(t, id, first)
	second := chunk(4, "append", "界")
	for range 2 {
		if got := f.ack(t, id, first, second); got.AckSeq != 4 {
			t.Fatal(got)
		}
	}
	usage := f.client.HGet(ctx, dispatchPrefix+"usage", id).Val()
	invalid(chunk(5, "append", "a"), chunk(6, "append", "b"))
	if f.client.XLen(ctx, dispatchPrefix+"events:"+id).Val() != 4 || f.client.HGet(ctx, dispatchPrefix+"usage", id).Val() != usage {
		t.Fatal("失败批次部分生效")
	}
	f.ack(t, id, chunk(5, "append", "a"))
	f.reject(t, id, chunk(6, "put", "x"), wire.Event{Seq: 7, Type: "done", SessionID: strings.Repeat("d", 64)})
	invalid(chunk(6, "append", "x"))
	other := chunk(6, "append", "x")
	other.MessageID, other.Part.ID = "a", "b:c"
	another := chunk(7, "append", "y")
	another.Part.ID = "d"
	f.ack(t, id, other, another)
	invalid(chunk(8, "append", "x"))
	f.ack(t, id, chunk(8, "put", "界"))
	f.ack(t, id, chunk(9, "append", strings.Repeat("x", 16381)))
	invalid(chunk(10, "append", "x"))
	if got := f.ack(t, id, wire.Event{Seq: 10, Type: "done", SessionID: f.send.SessionID}); got.State != "succeeded" {
		t.Fatal(got)
	}
}
