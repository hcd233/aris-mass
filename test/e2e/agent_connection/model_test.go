package agentconnection_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func modelOptions() []wire.ModelOption {
	return []wire.ModelOption{
		{Key: "A", Name: "Demo", Provider: "Left", Efforts: []string{}},
		{Key: "B", Name: "Demo", Provider: "Right", Efforts: []string{"low", "high"}, DefaultEffort: "low"},
	}
}

//nolint:paralleltest // 路由夹具在初始化时使用全局签名配置。
func TestAgentModelCatalog(t *testing.T) {
	a := newAgentHTTP(t, agentRedis(t))
	first := catalogFixture(t)
	reg := wire.RegisterInput{BootID: first.BootID, Name: "demo", OS: "darwin", Arch: "arm64", Version: "1", ProtocolVersion: 2}
	machine := agentSuccess[wire.RegisterResult](t, a.cli(t, "/register", agentJSON(t, reg))).MachineID
	first.ModelSelection, first.Parts, first.BaseRevision = true, 2, 0
	first.Models = modelOptions()[:1]
	first.Sessions[0].ModelKey, first.Sessions[0].Effort = "B", "high"
	last := first
	last.Part, last.Models = 1, modelOptions()[1:]
	last.Workspaces, last.Sessions = []wire.Workspace{}, []wire.Session{}
	report := func(in wire.ReportInput) {
		t.Helper()
		out := agentSuccess[wire.ReportResult](t, a.cli(t, "/report", agentJSON(t, in)))
		if out.Committed != (in.Part == 1) || out.NextPart != in.Part+1 {
			t.Fatal(out)
		}
	}
	report(first)
	changed := first
	changed.Models = modelOptions()[1:]
	agentRejected(t, a.cli(t, "/report", agentJSON(t, changed)), 200, 10009)
	report(last)
	report(last)
	list := agentSuccess[wire.MachineList](t, a.web(t, "/machine/list", nil))
	if len(list.Machines) != 1 || len(list.Machines[0].Harnesses) != 1 {
		t.Fatal(list)
	}
	path := "/catalog?machineId=" + machine + "&harness=codex&catalogId=" + list.Machines[0].Harnesses[0].CatalogID + "&part="
	models := []wire.ModelOption{}
	for _, part := range []string{"0", "1"} {
		page := agentSuccess[wire.CatalogPage](t, a.web(t, path+part, nil))
		if !page.ModelSelection || page.Parts != 2 {
			t.Fatal(page)
		}
		models = append(models, page.Models...)
	}
	if len(models) != 2 || models[0].Key != "A" || models[1].Key != "B" || models[0].Provider == models[1].Provider ||
		models[0].Name != models[1].Name || !slices.Equal(models[1].Efforts, []string{"low", "high"}) {
		t.Fatal(models)
	}
	other := agentJWT(t, 2, time.Hour)
	agentRejected(t, a.request(t, webAgentPath+path+"1", other, "", nil), 200, 10003)
	first.Generation++
	last.Generation++
	report(first)
	bad := last
	bad.Models = modelOptions()[1:]
	bad.Models[0].DefaultEffort = "missing"
	agentRejected(t, a.cli(t, "/report", agentJSON(t, bad)), 200, 10006)
	bad.ModelSelection, bad.Models = false, nil
	agentRejected(t, a.cli(t, "/report", agentJSON(t, bad)), 200, 10009)
	bad.ModelSelection, bad.Models = true, modelOptions()[:1]
	agentRejected(t, a.cli(t, "/report", agentJSON(t, bad)), 200, 10006)
	if old := agentSuccess[wire.CatalogPage](t, a.web(t, path+"1", nil)); len(old.Models) != 1 || old.Models[0].Key != "B" {
		t.Fatal("失败的目录替换了已发布版本")
	}
	task := sendFixture(t)
	task.MachineID, task.ModelKey, task.Effort = machine, "B", "high"
	agentRejected(t, a.request(t, webAgentPath+"/task", other, "", agentJSON(t, task)), 200, 10003)
	if out := agentSuccess[wire.TaskResult](t, a.web(t, "/task", agentJSON(t, task))); out.Task == nil || out.Task.State != "queued" {
		t.Fatal(out)
	}
	poll := wire.PollInput{BootID: reg.BootID, PollID: uuid.NewString(), Capacity: 1, ActiveTaskIDs: []string{}}
	got := agentSuccess[wire.PollResult](t, a.cli(t, "/poll", agentJSON(t, poll)))
	if got.Task == nil || *got.Task != task {
		t.Fatal(got)
	}
}

func modelDevice(t *testing.T) *dispatchFixture {
	t.Helper()
	f := newDispatch(t)
	if _, err := f.store.Offline(t.Context(), f.device, wire.OfflineInput{BootID: f.reg.BootID}); err != nil {
		t.Fatal(err)
	}
	f.reg.BootID, f.reg.ProtocolVersion = uuid.NewString(), 2
	if _, err := f.store.Register(t.Context(), f.device, f.reg); err != nil {
		t.Fatal(err)
	}
	f.catalog.BootID = f.reg.BootID
	return f
}

func modelDispatch(t *testing.T) *dispatchFixture {
	t.Helper()
	f := modelDevice(t)
	f.catalog.ModelSelection, f.catalog.Models = true, modelOptions()
	f.publish(t)
	f.send.ModelKey, f.send.Effort = "B", "high"
	return f
}

func (f *dispatchFixture) rejectSelection(t *testing.T, task wire.TaskInput) {
	t.Helper()
	if got, err := f.store.Submit(t.Context(), f.owner, task); err == nil {
		t.Fatalf("错误接纳模型设置: %v", got)
	}
}

func TestAgentModelSnapshotReuse(t *testing.T) {
	t.Parallel()
	f := modelDispatch(t)
	previous := f.machine(t).Harnesses[0].CatalogID
	f.publish(t)
	if f.machine(t).Harnesses[0].CatalogID != previous {
		t.Fatal("相同模型清单不应因上报代次变化而换版")
	}

	f.catalog.Models[1].Efforts = []string{"low"}
	f.publish(t)
	current := f.machine(t).Harnesses[0].CatalogID
	models := f.visible(t).Models
	if current == previous || len(models) != 2 || !slices.Equal(models[1].Efforts, []string{"low"}) {
		t.Fatal("仅模型档位变化时仍复用了旧清单")
	}
	f.rejectSelection(t, f.send)
	f.publish(t)
	if f.machine(t).Harnesses[0].CatalogID != current {
		t.Fatal("已发布的档位变化不应重复换版")
	}
}

func TestAgentModelExactCatalogSize(t *testing.T) {
	t.Parallel()
	f := modelDevice(t)
	f.catalog.ModelSelection, f.catalog.Models = true, modelOptions()
	f.send.ModelKey, f.send.Effort = "B", "high"
	base := f.catalog.Sessions[0]
	f.catalog.Sessions = make([]wire.Session, 8)
	for i := range f.catalog.Sessions {
		base.SessionID = strings.Repeat(strconv.Itoa(i), 64)
		f.catalog.Sessions[i] = base
	}
	f.publish(t)
	for _, item := range f.catalog.Sessions {
		send := f.send
		send.TaskID, send.SessionID = uuid.NewString(), item.SessionID
		f.deliver(t, send)
		events := eventFixture(t).Events
		events[4].SessionID = item.SessionID
		f.ack(t, send.TaskID, events...)
		f.catalog.BaseRevision++
	}
	want := wire.CatalogPage{
		CatalogID: uuid.NewString(), Parts: 1, Workspaces: f.catalog.Workspaces,
		Sessions: slices.Clone(f.catalog.Sessions), ModelSelection: true, Models: f.catalog.Models,
	}
	for i := range want.Sessions {
		want.Sessions[i].ModelKey, want.Sessions[i].Effort = "B", "high"
	}
	f.catalog.Workspaces[0].Path += strings.Repeat("x", (256<<10)-len(agentJSON(t, want)))
	f.catalog.Generation++
	t.Logf("上报 %d 字节，合并后 %d 字节", len(agentJSON(t, f.catalog)), len(agentJSON(t, want)))
	if out, err := f.store.Report(t.Context(), f.device, f.catalog); err != nil || !out.Committed {
		t.Fatal("恰好 256 KiB 的目录被拒绝", out, err)
	}
	if page := f.visible(t); page.Parts != 1 || len(agentJSON(t, page)) != 256<<10 {
		t.Fatal("未按实际可见页大小发布")
	}

	// 总页数实际从 9 变到 10 时，原来恰好满的第一页才需要腾出空间。
	in := f.catalog
	in.Generation++
	in.Parts = 9
	for i := range in.Parts {
		in.Part = i
		if i > 0 {
			in.Sessions, in.Models = []wire.Session{}, nil
			in.Workspaces = []wire.Workspace{{WorkspaceID: strings.Repeat(strconv.Itoa(i), 64), Path: "/"}}
			in.Workspaces[0].Path += strings.Repeat("x", (256<<10)-len(agentJSON(t, in)))
		}
		if _, err := f.store.Report(t.Context(), f.device, in); err != nil {
			t.Fatal(i, err)
		}
	}
	create := f.send
	create.Action, create.SessionID = "create", ""
	f.deliver(t, create)
	user := eventFixture(t).Events[1]
	user.Seq = 1
	bound := wire.Event{Seq: 2, Type: "bound", SessionID: f.send.SessionID}
	done := wire.Event{Seq: 3, Type: "done", SessionID: f.send.SessionID}
	f.ack(t, create.TaskID, user, bound, done)
	h := f.machine(t).Harnesses[0]
	if h.Parts != 10 || h.SessionCount != 9 {
		t.Fatal(h)
	}
	seen := map[string]bool{}
	for i := range h.Parts {
		q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: h.Harness, CatalogID: h.CatalogID, Part: i}
		page, err := f.store.Catalog(t.Context(), f.owner, q)
		if err != nil || page.Part != i || page.Parts != 10 || len(agentJSON(t, page)) > 256<<10 {
			t.Fatal("进位后页长度或页码错误", i, err)
		}
		for _, s := range page.Sessions {
			if seen[s.SessionID] || s.ModelKey != "B" || s.Effort != "high" {
				t.Fatal("重复会话或丢失偏好", s)
			}
			seen[s.SessionID] = true
		}
	}
	if len(seen) != 9 || !seen[f.send.SessionID] {
		t.Fatal(seen)
	}
}

func TestAgentModelEnumerationDisabled(t *testing.T) {
	t.Parallel()
	t.Run("从未枚举", func(t *testing.T) {
		t.Parallel()
		f := modelDevice(t)
		f.publish(t)
		f.deliver(t, f.send)
	})
	for _, when := range []string{"提交前", "排队后"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			f := modelDispatch(t)
			implicit := f.send
			implicit.TaskID, implicit.ModelKey, implicit.Effort = uuid.NewString(), "", ""
			f.deliver(t, f.send)
			f.ack(t, f.send.TaskID, eventFixture(t).Events...)
			f.catalog.BaseRevision++
			if when == "排队后" {
				f.submit(t, implicit)
			}
			f.catalog.ModelSelection, f.catalog.Models = false, nil
			f.publish(t)
			switch when {
			case "排队后":
				got, err := f.store.Poll(t.Context(), f.device, f.pollInput(1))
				if err != nil || got.Task != nil || len(got.Leases) != 0 {
					t.Fatal("撤销枚举后仍有投递", err)
				}
				if got := f.submit(t, implicit); got.Reason != "target_changed" {
					t.Fatal(got)
				}
			case "提交前":
				if _, err := f.store.Submit(t.Context(), f.owner, implicit); !errors.Is(err, ierr.ErrResourceLocked) {
					t.Fatal("撤销枚举后仍能隐式提交", err)
				}
			}
			implicit.TaskID, implicit.FollowNative = uuid.NewString(), true
			f.deliver(t, implicit)
		})
	}
}

func TestAgentImplicitSelection(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"原生", "原生档位", "重扫换模型", "重扫换档", "无枚举后启用", "无档后新增档"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := modelDispatch(t)
			ctx := t.Context()
			old := f.send
			old.TaskID, old.ModelKey, old.Effort = uuid.NewString(), "", ""
			session := &f.catalog.Sessions[0]
			session.ModelKey, session.Effort = "B", "high"
			switch mode {
			case "原生档位":
				f.send.Effort = ""
				f.deliver(t, f.send)
				f.ack(t, f.send.TaskID, eventFixture(t).Events...)
				f.catalog.BaseRevision++
			case "无枚举后启用":
				f.catalog.ModelSelection, f.catalog.Models = false, nil
				session.ModelKey, session.Effort = "", ""
			case "无档后新增档":
				session.ModelKey, session.Effort = "A", ""
			}
			f.publish(t)
			f.submit(t, old)
			switch mode {
			case "重扫换模型":
				session.ModelKey, session.Effort = "A", ""
			case "重扫换档":
				session.Effort = "low"
			case "无枚举后启用":
				f.catalog.ModelSelection, f.catalog.Models = true, modelOptions()
				session.ModelKey, session.Effort = "B", "high"
			case "无档后新增档":
				f.catalog.Models[0].Efforts = []string{"low"}
			}
			f.publish(t)
			poll := f.pollInput(1)
			for range 2 {
				out, err := f.store.Poll(ctx, f.device, poll)
				if err != nil {
					t.Fatal(err)
				}
				if mode != "原生" && mode != "原生档位" {
					if out.Task != nil || len(out.Leases) != 0 || f.submit(t, old).Reason != "target_changed" {
						t.Fatal("排队期间隐式设置改变，不得静默改派")
					}
					continue
				}
				want := old
				want.ModelKey, want.Effort = "B", f.send.Effort
				if out.Task == nil || *out.Task != want || len(out.Leases) != 1 || f.submit(t, old).State != "running" {
					t.Fatal("交付的模型、档位、原文或幂等状态不符")
				}
				if _, err := f.store.Submit(ctx, f.owner, want); !errors.Is(err, ierr.ErrDataExists) {
					t.Fatal("有效设置不得改变旧请求摘要", err)
				}
			}
			if mode == "原生" {
				f.ack(t, old.TaskID, eventFixture(t).Events...)
				f.catalog.BaseRevision++
				session.ModelKey, session.Effort = "A", ""
				f.publish(t)
				if f.visible(t).Sessions[0].ModelKey != "A" {
					t.Fatal("不能把隐式交付变成 Web 偏好")
				}
			}
		})
	}
}

func TestAgentModelDispatch(t *testing.T) {
	t.Parallel()
	t.Run("版本绑定、旧登记与跨启动批次隔离", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		v2 := f.reg
		v2.ProtocolVersion = 2
		if _, err := f.store.Register(ctx, f.device, v2); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("同一 boot 更换协议", err)
		}
		if err := f.client.HDel(ctx, dispatchPrefix+"machine:"+f.device.MachineID, "protocolVersion").Err(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Register(ctx, f.device, f.reg); err != nil {
			t.Fatal(err)
		}
		if _, err := f.store.Register(ctx, f.device, v2); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal(err)
		}
		in := f.catalog
		in.Generation++
		in.ModelSelection, in.Models = true, modelOptions()
		if _, err := f.store.Report(ctx, f.device, in); err == nil {
			t.Fatal("v1 上报模型")
		}
		in.ModelSelection, in.Models = false, nil
		in.Sessions[0].FollowNative = true
		if _, err := f.store.Report(ctx, f.device, in); err == nil {
			t.Fatal("v1 上报会话设置")
		}
		task := f.send
		task.ModelKey = "A"
		f.rejectSelection(t, task)
		task.ModelKey, task.FollowNative = "", true
		f.rejectSelection(t, task)
		f.deliver(t, f.send)
		page := f.visible(t)
		if _, err := f.store.Offline(ctx, f.device, wire.OfflineInput{BootID: f.reg.BootID}); err != nil {
			t.Fatal(err)
		}
		v2.BootID = uuid.NewString()
		if _, err := f.store.Register(ctx, f.device, v2); err != nil {
			t.Fatal(err)
		}
		q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: "codex", CatalogID: page.CatalogID}
		if _, err := f.store.Catalog(ctx, f.owner, q); err == nil {
			t.Fatal("新批次未上报时仍可读旧目录")
		}
	})
	t.Run("按账号和设备校验成员、档位、待确认和空目录", func(t *testing.T) {
		t.Parallel()
		f := modelDispatch(t)
		ctx := t.Context()
		task := f.send
		task.ModelKey = "A"
		f.rejectSelection(t, task)
		task.ModelKey, task.Effort = "missing", ""
		f.rejectSelection(t, task)
		task.ModelKey = ""
		f.rejectSelection(t, task)
		if _, err := f.store.Submit(ctx, port.Actor{UserID: 2}, f.send); !errors.Is(err, ierr.ErrDataNotExists) {
			t.Fatal(err)
		}
		other := f.device
		other.MachineID = strings.Repeat("d", 64)
		if _, err := f.store.Register(ctx, other, f.reg); err != nil {
			t.Fatal(err)
		}
		in := f.catalog
		in.BaseRevision, in.Models = 0, modelOptions()[:1]
		if _, err := f.store.Report(ctx, other, in); err != nil {
			t.Fatal(err)
		}
		wrong := f.send
		wrong.MachineID = other.MachineID
		f.rejectSelection(t, wrong)
		f.catalog.Models = []wire.ModelOption{}
		f.publish(t)
		task.Action, task.SessionID = "create", ""
		f.rejectSelection(t, task)
		task.FollowNative = true
		f.rejectSelection(t, task)
		history := f.send
		history.Action, history.Text, history.ModelKey, history.Effort = "history", "", "", ""
		f.deliver(t, history)
	})
	for _, removed := range []string{"模型", "档位"} {
		t.Run("排队后撤销"+removed, func(t *testing.T) {
			t.Parallel()
			f := modelDispatch(t)
			f.submit(t, f.send)
			for _, set := range []struct{ key, effort string }{{"A", "high"}, {"B", "low"}} {
				changed := f.send
				changed.ModelKey, changed.Effort = set.key, set.effort
				if _, err := f.store.Submit(t.Context(), f.owner, changed); !errors.Is(err, ierr.ErrDataExists) {
					t.Fatal(err)
				}
			}
			if removed == "模型" {
				f.catalog.Models = f.catalog.Models[:1]
			} else {
				f.catalog.Models[1].Efforts = []string{"low"}
			}
			f.publish(t)
			if got := f.poll(t, f.pollInput(1)); got.Task != nil || len(got.Leases) != 0 {
				t.Fatal("投递了已失效的选择", got)
			}
			if got := f.submit(t, f.send); got.State != "failed" || got.Reason != "target_changed" || got.LastSeq != 1 {
				t.Fatal(got)
			}
		})
	}
}
