package agent_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func TestAgentCatalog(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]func(*testing.T){
		"扫描状态与分片同步独立去重":   catalogLog,
		"版本表缺项阻塞同步直到完整发布": catalogRevisionLog,
		"目录及身份隔离":         catalogIdentity,
		"复核目录程序和会话文件":     catalogVerify,
		"安全能力与本地占用":       catalogCapabilities,
		"按实际字节分页且不泄露原生数据": catalogPages,
		"超限与部分扫描失败保留上版":   catalogDegraded,
		"坏记录计数留在本机":       catalogSkipped,
		"写入取消旧扫描且等待全新轮询":  catalogWrite,
		"周期重扫去重但更新本机句柄":   catalogPeriodic,
		"仅模型档位变化也重新发布":    catalogModelRefresh,
		"未确认和降级后重新上报":     catalogUncertain,
		"并行重扫保留已核验的回写": func(t *testing.T) {
			t.Helper()
			catalogConcurrentWrite(t, false)
		},
		"并行重扫不得接管替换文件": func(t *testing.T) {
			t.Helper()
			catalogConcurrentWrite(t, true)
		},
		"分页冲突从头扫描":      catalogConflict,
		"启动目录重扫不能跟随替换":  catalogStartChanged,
		"会话目录别名被重定向":    catalogAliasChanged,
		"瞬态错误重传同页":      catalogRetry,
		"扫描异常时立即停用旧目标":  catalogDisable,
		"取消旧扫描仍须处理认证失效": catalogAuth,
		"持续断网不阻塞定时重扫": func(t *testing.T) {
			t.Helper()
			catalogRetryRescan(t, false)
		},
		"持续断网不阻塞历史任务后重扫": func(t *testing.T) {
			t.Helper()
			catalogRetryRescan(t, true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, test)
		})
	}
}

type catalogData struct {
	BootID       string              `json:"bootId"`
	Registration wire.RegisterResult `json:"registration"`
	ID           string              `json:"id"`
	File         string              `json:"file"`
	Prompt       string              `json:"prompt"`
	WorkspaceID  string              `json:"workspaceId"`
	SessionID    string              `json:"sessionId"`
}

type catalogAdapter struct {
	snapshot     native.Snapshot
	pages        []wire.ReportInput
	scanErr      error
	scans        int
	beforeScan   func(context.Context)
	beforeReport func(context.Context, wire.ReportInput) error
}

func (a *catalogAdapter) Scan(ctx context.Context, _ string) (native.Snapshot, error) {
	a.scans++
	if a.beforeScan != nil {
		a.beforeScan(ctx)
	}
	return a.snapshot, a.scanErr
}

func (*catalogAdapter) Run(context.Context, native.Target, wire.TaskInput, func(wire.Event) error) error {
	panic("扫描不得执行任务")
}

type catalogCase struct {
	catalogData
	cwd    string
	tools  map[string]*catalogAdapter
	events *agent.EventLog
}

func newCatalogCase(t *testing.T) *catalogCase {
	t.Helper()
	raw, err := os.ReadFile("fixtures/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &catalogCase{tools: map[string]*catalogAdapter{}}
	if err := sonic.Unmarshal(raw, &f.catalogData); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.cwd = filepath.Join(root, "repo")
	if err := os.Mkdir(f.cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "pi"} {
		binary := filepath.Join(root, name)
		if err := os.WriteFile(binary, []byte("stub"), 0o500); err != nil { //nolint:gosec // 临时目录内需模拟仅所有者可执行的程序
			t.Fatal(err)
		}
		session := native.Session{ID: f.ID, CWD: f.cwd, UpdatedAt: time.Now(), Capabilities: []string{"history", "send", "rename", "archive"}}
		if name == "pi" {
			session.File = filepath.Join(root, f.File)
			if err := os.WriteFile(session.File, []byte(f.Prompt), 0o600); err != nil {
				t.Fatal(err)
			}
			session.FileInfo, err = os.Stat(session.File)
			if err != nil {
				t.Fatal(err)
			}
		}
		f.tools[name] = &catalogAdapter{snapshot: native.Snapshot{
			Status: "ready", Version: "1.0", Binary: binary, Capabilities: []string{"create", "history", "send", "rename", "archive"},
			Sessions: []native.Session{session},
		}}
	}
	return f
}

func (f *catalogCase) run(t *testing.T) *agent.Catalog {
	t.Helper()
	c := agent.NewCatalog(agent.CatalogInput{
		CWD: f.cwd, BootID: f.BootID, Registration: f.Registration, Events: f.events,
		Discover: func(name string) native.Adapter { return f.tools[name] },
		Report: func(ctx context.Context, in wire.ReportInput) (wire.ReportResult, error) {
			a := f.tools[in.Harness]
			a.pages = append(a.pages, in)
			if a.beforeReport != nil {
				if err := a.beforeReport(ctx, in); err != nil {
					return wire.ReportResult{}, err
				}
			}
			return wire.ReportResult{Generation: in.Generation, NextPart: in.Part + 1, Committed: in.Part+1 == in.Parts}, nil
		},
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	synctest.Wait()
	return c
}

func (f *catalogCase) task(name, action string) wire.TaskInput {
	session := f.tools[name].pages[0].Sessions[0]
	in := wire.TaskInput{TaskID: uuid.NewString(), MachineID: f.Registration.MachineID, Harness: name, Action: action,
		WorkspaceID: session.WorkspaceID, SessionID: session.SessionID}
	switch action {
	case "create":
		in.SessionID = ""
		in.Text = f.Prompt
	case "send":
		in.Text = f.Prompt
	case "rename":
		in.Title = "新标题"
	}
	return in
}

func TestAgentModelSnapshot(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newCatalogCase(t)
		codex, pi := f.tools["codex"], f.tools["pi"]
		codex.snapshot.ModelSelection = true
		for i := range 1200 {
			provider, id := "PRIVATE_PROVIDER_"+strconv.Itoa(i), "PRIVATE_CALL_ID"
			model := native.Model{Provider: provider, ID: id, Option: wire.ModelOption{
				Key: native.ModelKey("codex", provider, id), Name: strings.Repeat("同", 88),
				Provider: "safe-" + strconv.Itoa(i), Efforts: []string{"low", "high"}, DefaultEffort: "low",
			}}
			codex.snapshot.Models = append(codex.snapshot.Models, model)
		}
		models := codex.snapshot.Models
		chosen := models[1]
		if chosen.Option.Key == models[0].Option.Key || chosen.Option.Key == native.ModelKey("pi", chosen.Provider, chosen.ID) ||
			native.ModelKey("pi", "a:b", "c") == native.ModelKey("pi", "a", "b:c") ||
			chosen.Option.Key != native.ModelKey("codex", chosen.Provider, chosen.ID) {
			t.Fatal("模型 key 必须按三元组稳定且无歧义地派生")
		}
		codex.snapshot.Sessions[0].ModelKey, codex.snapshot.Sessions[0].Effort = chosen.Option.Key, "high"
		c := f.run(t)
		if len(codex.pages) < 2 || len(pi.pages) != 1 || pi.pages[0].ModelSelection || len(pi.pages[0].Models) > 0 {
			t.Fatal("模型不得跨工具共享或作为页头重复发布")
		}
		var n int
		for i, page := range codex.pages {
			raw, err := sonic.Marshal(page)
			if err != nil || len(raw) > 256<<10 || strings.Contains(string(raw), "PRIVATE_") || !page.ModelSelection ||
				page.Part != i || page.Parts != len(codex.pages) {
				t.Fatal("分页或本机绑定隔离错误")
			}
			for _, opt := range page.Models {
				if n >= len(models) || opt.Key != models[n].Option.Key || !opt.Valid() {
					t.Fatal("模型跨页缺失、重排或非法")
				}
				n++
			}
		}
		if s := codex.pages[0].Sessions[0]; n != len(models) || s.ModelKey != chosen.Option.Key || s.Effort != "high" {
			t.Fatal("本机确认的会话选择未随清单上报")
		}
		in := f.task("codex", "send")
		in.ModelKey, in.Effort = chosen.Option.Key, "high"
		bad := in
		bad.Effort = "revoked"
		wrongDevice := in
		wrongDevice.MachineID = strings.Repeat("b", 64)
		for _, invalid := range []wire.TaskInput{bad, wrongDevice} {
			if target, err := c.Resolve(invalid); !errors.Is(err, native.ErrTargetChanged) || target.Model != nil {
				t.Fatal("非法选模不能占用目标或泄露绑定")
			}
		}
		target, err := c.Resolve(in)
		if err != nil || target.Model == nil || target.Model.Provider != chosen.Provider || target.Model.ID != chosen.ID ||
			target.Effort != "high" || target.CheckModel(models) != nil {
			t.Fatal("执行前未解析到同一提供方和档位", err)
		}
		raw, err := sonic.Marshal(target)
		if err != nil || strings.Contains(string(raw), "PRIVATE_") {
			t.Fatal("目标序列化泄露私有绑定")
		}
		withdrawn := chosen
		withdrawn.Option.Efforts = []string{"low"}
		for _, current := range [][]native.Model{nil, {models[0]}, {withdrawn}, {chosen, chosen}} {
			if !errors.Is(target.CheckModel(current), native.ErrTargetChanged) {
				t.Fatal("目标执行进程的目录已变化")
			}
		}
		if !errors.Is(target.Check(bad), native.ErrTargetChanged) {
			t.Fatal("选模复核未绑定档位")
		}
		c.Finish(in)
		in.ModelKey, in.Effort, in.FollowNative = "", "", true
		if local, err := c.Resolve(in); err != nil || local.Model != nil || local.Effort != "" || local.CheckModel(nil) != nil {
			t.Fatal("显式跟随本机不得携带覆盖", err)
		}
	})
}

func TestAgentUnsafeModel(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newCatalogCase(t)
		snapshot := &f.tools["codex"].snapshot
		key := native.ModelKey("codex", "local", "model")
		snapshot.ModelSelection = true
		snapshot.Models = []native.Model{{Provider: "local", ID: "model", Option: wire.ModelOption{
			Key: key, Name: "safe", Efforts: []string{"sk-PRIVATE_CANARY"},
		}}}
		snapshot.Sessions[0].ModelKey, snapshot.Sessions[0].Effort = key, "sk-PRIVATE_CANARY"
		c := f.run(t)
		page := f.tools["codex"].pages[0]
		raw, err := sonic.Marshal(page)
		if err != nil || strings.Contains(string(raw), "PRIVATE_CANARY") || len(page.Models) != 0 {
			t.Error("凭据形态的档位经目录或会话泄露")
		}
		if _, err := c.Resolve(f.task("codex", "history")); err != nil {
			t.Fatal("模型目录异常不应丢失历史读取能力", err)
		}
	})
}

func TestAgentEmptyModels(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newCatalogCase(t)
		codex := f.tools["codex"]
		codex.snapshot.ModelSelection = true
		c := f.run(t)
		page := codex.pages[0]
		if !page.ModelSelection || slices.Contains(page.Capabilities, "create") || slices.Contains(page.Sessions[0].Capabilities, "send") {
			t.Fatal("明确为空的目录仍允许生成")
		}
		if _, err := c.Resolve(f.task("codex", "send")); !errors.Is(err, native.ErrTargetChanged) {
			t.Fatal("模型撤空时不得继续运行")
		}
		if _, err := c.Resolve(f.task("codex", "history")); err != nil {
			t.Fatal("空模型目录不影响历史", err)
		}
	})
}

func (f *catalogCase) capture(t *testing.T) func() []agent.LogEntry {
	t.Helper()
	root, path := logPath(t)
	f.events = agent.NewEventLog(holdLogLock(t, root), testLogBoot)
	t.Cleanup(f.events.Close)
	return func() []agent.LogEntry {
		t.Helper()
		synctest.Wait()
		entries, invalid := readLog(t, root, agent.LogOptions{Tail: 100})
		if invalid != 0 || f.events.Failed() {
			t.Fatal("事件不符合白名单或写入失败")
		}
		raw, _ := os.ReadFile(path)
		for _, bait := range []string{f.cwd, f.ID, f.Prompt, f.BootID, "private-"} {
			if strings.Contains(string(raw), bait) {
				t.Fatal("原始数据进入日志")
			}
		}
		return entries
	}
}

func catalogRevisionLog(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	delete(f.Registration.CatalogRevisions, "pi")
	read := f.capture(t)
	c := f.run(t)
	check := func(want ...string) {
		t.Helper()
		var got []string
		for _, e := range read() {
			if e.Event == "sync_failed" || e.Event == "sync_recovered" {
				got = append(got, e.Tool+":"+e.Event)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("同步事件 %v，预期 %v", got, want)
		}
	}
	check("pi:sync_failed")
	for range 2 {
		c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 0})
	}
	if f.tools["pi"].scans != 0 || f.tools["codex"].scans != 1 {
		t.Fatal("无效版本表不能触发扫描")
	}
	in := f.task("codex", "rename")
	if _, err := c.Resolve(in); err != nil {
		t.Fatal(err)
	}
	old := c.BeginPoll()
	c.Finish(in)
	c.ApplyPoll(old, map[string]int64{})
	current := c.BeginPoll()
	c.ApplyPoll(old, map[string]int64{})
	check("pi:sync_failed")
	c.ApplyPoll(current, map[string]int64{"codex": 1})
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 1, "pi": -1})
	check("pi:sync_failed", "codex:sync_failed")
	gate := make(chan struct{})
	f.tools["pi"].beforeReport = func(ctx context.Context, _ wire.ReportInput) error {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 1, "pi": 4})
	check("pi:sync_failed", "codex:sync_failed", "codex:sync_recovered")
	close(gate)
	check("pi:sync_failed", "codex:sync_failed", "codex:sync_recovered", "pi:sync_recovered")
}

func catalogLog(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	read := f.capture(t)
	pi := f.tools["pi"]
	pi.beforeScan = func(context.Context) {
		switch pi.scans {
		case 2, 3:
			pi.scanErr = os.ErrPermission
			pi.snapshot.Skipped = 1
		case 4:
			pi.scanErr = nil
			pi.snapshot = native.Snapshot{Status: "missing"}
		}
	}
	codex := f.tools["codex"]
	catalogMany(codex, 1200)
	codex.beforeReport = func(_ context.Context, in wire.ReportInput) error {
		if in.Generation == 1 && in.Part == 1 {
			return ierr.ErrProxySend
		}
		if in.Generation == 2 && in.Part == 1 {
			return ierr.New(ierr.ErrBadRequest, "private-response")
		}
		return nil
	}
	c := f.run(t)
	for range 4 {
		catalogTick()
	}
	if c.Status("codex").SessionCount != 1200 {
		t.Fatal("恢复后未发布完整清单")
	}
	got := map[string][]string{}
	for _, e := range read() {
		got[e.Tool] = append(got[e.Tool], e.Event+":"+e.Reason)
		if e.Event == "tool_degraded" && e.Skipped != 1 {
			t.Fatal(e)
		}
	}
	if !slices.Equal(got["pi"], []string{"tool_ready:", "tool_degraded:", "tool_missing:"}) ||
		!slices.Equal(got["codex"], []string{"sync_failed:network", "sync_recovered:", "tool_ready:"}) {
		t.Fatalf("重复重试、分片提前恢复或遗漏状态：%v", got)
	}
}

func catalogIdentity(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	a, b := native.WorkspaceID("pi", "/a/repo"), native.WorkspaceID("pi", "/b/repo")
	if a == native.WorkspaceID("codex", "/a/repo") || a == b || b != f.WorkspaceID || native.SessionID("pi", b, f.ID) != f.SessionID {
		t.Fatal("工具、规范路径和原生 ID 应按字节长度分隔")
	}
	codex, pi := f.tools["codex"], f.tools["pi"]
	codex.snapshot.Sessions = nil
	link := f.cwd + "-link"
	if err := os.Symlink(f.cwd, link); err != nil {
		t.Fatal(err)
	}
	pi.snapshot.Sessions[0].CWD = link
	c := f.run(t)
	if len(pi.pages[0].Workspaces) != 1 || len(codex.pages[0].Workspaces) != 1 || pi.pages[0].Workspaces[0].Path != f.cwd {
		t.Fatal("必须包含启动目录并按真实路径去重")
	}
	initial := pi.pages[0].Sessions[0]
	if !strings.HasPrefix(initial.Title, "未命名会话") || !strings.Contains(initial.Title, initial.SessionID[:6]) {
		t.Fatal("无标题不得自动使用正文或原生 ID")
	}
	in := f.task("pi", "create")
	target, err := c.Resolve(in)
	if err != nil || target.CWD != f.cwd || target.NativeID != "" || target.File != "" || target.Adapter != pi {
		t.Fatal("新建只绑定工作目录", err)
	}
	pi.snapshot.Sessions[0].Title = "新标题"
	pi.snapshot.Sessions[0].CWD = f.cwd
	f.run(t)
	renamed := pi.pages[1].Sessions[0]
	if renamed.SessionID != initial.SessionID || renamed.Title != "新标题" {
		t.Fatal("重启、改名和路径别名不能改变身份")
	}
}

func catalogVerify(t *testing.T) {
	t.Helper()
	for _, kind := range []string{"cwd", "binary", "file", "file-link"} {
		f := newCatalogCase(t)
		c := f.run(t)
		in := f.task("pi", "send")
		snapshot := f.tools["pi"].snapshot
		path := snapshot.Sessions[0].File
		switch kind {
		case "cwd":
			path = f.cwd
		case "binary":
			path = snapshot.Binary
		}
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "cwd":
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		case "file-link":
			if err := os.Symlink(path+".old", path); err != nil {
				t.Fatal(err)
			}
		default:
			if err := os.WriteFile(path, []byte(f.Prompt), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.Resolve(in); !errors.Is(err, native.ErrTargetChanged) {
			t.Fatalf("%s 被替换后不允许写入: %v", kind, err)
		}
	}
}

func catalogCapabilities(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	codex := f.tools["codex"]
	original := codex.snapshot.Sessions[0]
	missing := original
	missing.ID, missing.CWD = "gone", f.cwd+"-gone"
	busy := original
	busy.ID, busy.Busy = "occupied", true
	unknown := original
	unknown.ID, unknown.Capabilities = "unknown", nil
	codex.snapshot.Sessions = []native.Session{missing, busy, unknown, original}
	codex.snapshot.Capabilities = []string{"create", "history", "send"}
	c := f.run(t)
	rows := codex.pages[0].Sessions
	for _, s := range rows[:2] {
		if !slices.Equal(s.Capabilities, []string{"history"}) {
			t.Fatal("仅有可验证的历史读取可保留")
		}
	}
	if rows[2].Capabilities == nil || len(rows[2].Capabilities) > 0 || slices.Contains(rows[3].Capabilities, "rename") {
		t.Fatal("能力必须同时由会话与工具明确支持")
	}
	in := f.task("codex", "history")
	if _, err := c.Resolve(in); err != nil {
		t.Fatal("缺失目录仍能读历史", err)
	}
	if _, err := c.Resolve(in); !errors.Is(err, native.ErrBusy) {
		t.Fatal("同一会话只能有一个任务", err)
	}
	c.Finish(in)
	synctest.Wait()
	if codex.scans != 2 {
		t.Fatal("历史任务结束应重扫")
	}
	for _, mutate := range []func(*wire.TaskInput){
		func(v *wire.TaskInput) { v.MachineID = strings.Repeat("e", 64) },
		func(v *wire.TaskInput) { v.Harness = "pi" },
		func(v *wire.TaskInput) { v.WorkspaceID = rows[1].WorkspaceID },
		func(v *wire.TaskInput) { v.Action = "exec" },
		func(v *wire.TaskInput) { v.Before = "/tmp/other" },
		func(v *wire.TaskInput) { v.Text = "--other" },
		func(v *wire.TaskInput) { v.Action = "archive" },
		func(v *wire.TaskInput) { v.SessionID = rows[2].SessionID; v.WorkspaceID = rows[2].WorkspaceID },
	} {
		bad := in
		mutate(&bad)
		if _, err := c.Resolve(bad); err == nil {
			t.Fatal("接受目标或参数不匹配的动作")
		}
	}
	send := f.task("pi", "send")
	target, err := c.Resolve(send)
	if err != nil || target.NativeID != f.ID || target.FileInfo == nil || target.Check(send) != nil {
		t.Fatal("完整目标应可复核", err)
	}
	send.SessionID = rows[1].SessionID
	if target.Check(send) == nil {
		t.Fatal("复核不得跨会话")
	}
}

func catalogMany(a *catalogAdapter, n int) {
	first := a.snapshot.Sessions[0]
	first.Title = strings.Repeat("測\"\\", 40)
	a.snapshot.Sessions = make([]native.Session, n)
	for i := range n {
		a.snapshot.Sessions[i] = first
		a.snapshot.Sessions[i].ID = first.ID + strconv.Itoa(i)
	}
}

func catalogPages(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	codex := f.tools["codex"]
	catalogMany(codex, 1200)
	f.run(t)
	if len(codex.pages) < 2 {
		t.Fatal("未按序分页")
	}
	for name, tool := range f.tools {
		var sessions, workspaces int
		for i, p := range tool.pages {
			data, err := sonic.MarshalString(p)
			if err != nil || len(data) > 262144 || p.Parts != len(tool.pages) || p.Part != i || p.Generation != 1 ||
				p.BaseRevision != f.Registration.CatalogRevisions[name] || p.Sessions == nil || p.Workspaces == nil {
				t.Fatalf("第 %d 页超限或元数据不一致: %v", i, err)
			}
			if strings.Contains(data, f.Prompt) || strings.Contains(data, f.File) || strings.Contains(data, f.ID) || strings.Contains(data, tool.snapshot.Binary) {
				t.Fatal("清单泄露本地句柄或正文")
			}
			sessions += len(p.Sessions)
			workspaces += len(p.Workspaces)
		}
		if sessions != len(tool.snapshot.Sessions) || workspaces != 1 {
			t.Fatal("分页丢失或重复记录")
		}
	}
}

func catalogTick() {
	<-time.After(time.Minute)
	synctest.Wait()
}

func catalogModelRefresh(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	pi.snapshot.ModelSelection = true
	pi.snapshot.Models = []native.Model{{Provider: "local", ID: "model", Option: wire.ModelOption{
		Key: native.ModelKey("pi", "local", "model"), Name: "safe", Efforts: []string{"low", "high"},
	}}}
	pi.beforeScan = func(context.Context) {
		if pi.scans == 2 {
			pi.snapshot.Models[0].Option.Efforts = []string{"low"}
		}
	}
	f.run(t)
	catalogTick()
	catalogTick()
	if len(pi.pages) != 2 || len(pi.pages[1].Models) != 1 || !slices.Equal(pi.pages[1].Models[0].Efforts, []string{"low"}) {
		t.Fatal("仅模型档位变化应重新发布一次，随后未变化的清单应去重")
	}
}

func catalogPeriodic(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	path := pi.snapshot.Sessions[0].File
	pi.beforeScan = func(context.Context) {
		if pi.scans > 1 {
			pi.snapshot.Sessions[0].FileInfo, pi.scanErr = os.Stat(path)
			pi.snapshot.Skipped = 1
		}
	}
	c := f.run(t)
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(f.Prompt), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	catalogTick()
	catalogTick()
	if pi.scans != 3 || len(pi.pages) != 1 || c.Skipped("pi") != 1 {
		t.Fatalf("未变化的清单应只在本机重扫：扫描 %d，上报 %d", pi.scans, len(pi.pages))
	}
	in := f.task("pi", "history")
	target, err := c.Resolve(in)
	if err != nil || !os.SameFile(target.FileInfo, info) {
		t.Fatal("去重不能保留已失效的旧句柄", err)
	}
	c.Finish(in)
	synctest.Wait()
	if len(pi.pages) != 2 {
		t.Fatal("任务完成的显式刷新不能被周期去重吞掉")
	}
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 0, "pi": 5})
	synctest.Wait()
	if len(pi.pages) != 3 || pi.pages[2].BaseRevision != 5 {
		t.Fatal("跨版本必须重新发布完整清单")
	}
}

func catalogUncertain(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	// 下一次虚拟时钟推进后上报协程会继续追加 pages，只观察已发布的代次。
	var reported atomic.Int64
	pi.beforeReport = func(_ context.Context, in wire.ReportInput) error {
		reported.Store(in.Generation)
		if in.Generation == 2 {
			return ierr.ErrProxyResponse
		}
		return nil
	}
	pi.beforeScan = func(context.Context) {
		switch pi.scans {
		case 2:
			pi.snapshot.Sessions[0].Title = "临时标题"
		case 3:
			pi.snapshot.Sessions[0].Title = ""
		case 4:
			pi.scanErr = os.ErrPermission
		case 5:
			pi.scanErr = nil
		}
	}
	c := f.run(t)
	catalogTick()
	catalogTick()
	if reported.Load() != 3 {
		t.Fatal("新内容未获确认，即使恢复旧快照也必须重发")
	}
	catalogTick()
	catalogTick()
	if c.Status("pi").Status != "ready" || reported.Load() != 5 {
		t.Fatal("降级恢复不能复用降级前的确认")
	}
}

func catalogDegraded(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	codex, pi := f.tools["codex"], f.tools["pi"]
	codex.beforeScan = func(context.Context) {
		switch codex.scans {
		case 2:
			codex.scanErr = os.ErrPermission
		case 3:
			codex.scanErr = nil
			catalogMany(codex, 33000)
		case 4:
			codex.snapshot.Status = "missing"
		}
	}
	pi.beforeScan = func(context.Context) {
		if pi.scans == 2 {
			pi.snapshot.Sessions = nil
		}
	}
	c := f.run(t)
	catalogTick()
	if codex.pages[1].Status != "degraded" || c.Status("codex").SessionCount != 1 || pi.pages[1].Status != "ready" || c.Status("pi").SessionCount != 0 {
		t.Fatal("不完整扫描保留上一版且不影响另一工具")
	}
	if _, err := c.Resolve(f.task("codex", "send")); err == nil {
		t.Fatal("降级期间不得使用旧句柄")
	}
	catalogTick()
	catalogTick()
	page := codex.pages[2]
	if len(codex.pages) != 4 || page.Status != "degraded" || page.Parts != 1 || len(page.Sessions)+len(page.Workspaces) != 0 {
		t.Fatal("超过 16 MiB 应在第 0 页前改报异常")
	}
	if codex.pages[3].Status != "missing" || c.Status("codex").SessionCount != 1 {
		t.Fatal("工具移除不会清空上次快照")
	}
}

func catalogSkipped(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	pi.snapshot.Skipped = 1
	pi.beforeScan = func(context.Context) {
		switch pi.scans {
		case 2:
			pi.snapshot = native.Snapshot{Status: "degraded", Skipped: 2}
		case 3:
			pi.snapshot = native.Snapshot{Status: "missing"}
		}
	}
	c := f.run(t)
	if c.Skipped("pi") != 1 || c.Skipped("codex") != 0 {
		t.Fatal("各工具的跳过计数应独立")
	}
	catalogTick()
	summary := c.Status("pi")
	if c.Skipped("pi") != 2 || summary.SessionCount != 1 || summary.Status != "degraded" {
		t.Fatal("降级时应保留已发布清单并刷新本机计数")
	}
	catalogTick()
	if c.Skipped("pi") != 0 {
		t.Fatal("工具消失后仍保留旧计数")
	}
}

func catalogWrite(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	pi.beforeScan = func(ctx context.Context) {
		if pi.scans == 2 {
			<-ctx.Done()
		}
	}
	c := f.run(t)
	oldPoll := c.BeginPoll()
	catalogTick()
	in := f.task("pi", "rename")
	if _, err := c.Resolve(in); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	c.Finish(in)
	revisions := map[string]int64{"codex": 0, "pi": 5}
	c.ApplyPoll(oldPoll, revisions)
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 0})
	catalogTick()
	if len(pi.pages) != 1 || pi.scans != 2 {
		t.Fatal("迟到或残缺 poll 不得使旧扫描重新发布")
	}
	pi.snapshot.Sessions[0].Title = in.Title
	c.ApplyPoll(c.BeginPoll(), revisions)
	synctest.Wait()
	if len(pi.pages) != 2 || pi.pages[1].BaseRevision != 5 || pi.pages[1].Generation <= 2 || pi.pages[1].Sessions[0].Title != in.Title {
		t.Fatal("新轮询后需要完整重扫并重置 baseRevision")
	}
}

func catalogConcurrentWrite(t *testing.T, replace bool) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	c := f.run(t)
	in := f.task("pi", "send")
	target, err := c.Resolve(in)
	if err != nil {
		t.Fatal(err)
	}
	create := f.task("pi", "create")
	if _, err = c.Resolve(create); err != nil {
		t.Fatal(err)
	}
	catalogTick()
	if pi.scans != 1 {
		t.Fatal("新建尚未绑定，不能提前发布")
	}
	if replace {
		if err = os.Rename(target.File, target.File+".old"); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(target.File, []byte(f.Prompt), 0o600); err != nil {
			t.Fatal(err)
		}
		pi.snapshot.Sessions[0].FileInfo, err = os.Stat(target.File)
		if err != nil {
			t.Fatal(err)
		}
	}
	c.Finish(create)
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 0, "pi": 5})
	synctest.Wait()
	if len(pi.pages) != 2 || pi.pages[1].BaseRevision != 5 {
		t.Fatal("新建结束后应独立重扫")
	}
	if row := pi.pages[1].Sessions[0]; !row.Busy || row.Capabilities == nil || len(row.Capabilities) != 0 {
		t.Fatal("重扫不得提前授予正在写入的会话任何能力", row)
	}
	if _, err = c.Resolve(f.task("pi", "rename")); !errors.Is(err, native.ErrBusy) {
		t.Fatal("同会话仍须互斥", err)
	}
	if !replace {
		if err = os.WriteFile(target.File, []byte(f.Prompt+"回复"), 0o600); err != nil {
			t.Fatal(err)
		}
		saved, statErr := os.Stat(target.File)
		if statErr != nil {
			t.Fatal(statErr)
		}
		target.RecordWrite(saved)
	}
	c.Finish(in)
	_, err = c.Resolve(f.task("pi", "rename"))
	if replace && !errors.Is(err, native.ErrTargetChanged) || !replace && err != nil {
		t.Fatal("后续任务仅可接受原文件的已核验写入", err)
	}
}

func catalogConflict(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	codex := f.tools["codex"]
	catalogMany(codex, 1200)
	codex.beforeReport = func(_ context.Context, in wire.ReportInput) error {
		if in.Generation == 1 && in.Part == 1 {
			return ierr.ErrResourceLocked
		}
		return nil
	}
	c := f.run(t)
	catalogTick()
	if len(codex.pages) != 2 || c.Status("codex").SessionCount != 0 {
		t.Fatal("冲突时不得发布残缺版本或直接换号重发")
	}
	codex.snapshot.Sessions = codex.snapshot.Sessions[:1]
	c.ApplyPoll(c.BeginPoll(), map[string]int64{"codex": 1, "pi": 4})
	synctest.Wait()
	page := codex.pages[2]
	if codex.scans != 2 || len(codex.pages) != 3 || page.BaseRevision != 1 || page.Generation != 2 || len(page.Sessions) != 1 {
		t.Fatal("过期分页应在新 poll 后从第 0 页重扫")
	}
}

func catalogStartChanged(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	codex := f.tools["codex"]
	codex.snapshot.Sessions = nil
	f.run(t)
	if err := os.Rename(f.cwd, f.cwd+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(f.cwd), f.cwd); err != nil {
		t.Fatal(err)
	}
	catalogTick()
	got := codex.pages[1].Workspaces
	if len(got) != 1 || got[0].Path != f.cwd || got[0].Available {
		t.Fatal("重扫不得将启动目录重定向到新目标")
	}
}

func catalogAliasChanged(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	link := f.cwd + ".alias"
	if err := os.Symlink(f.cwd, link); err != nil {
		t.Fatal(err)
	}
	f.tools["pi"].snapshot.Sessions[0].CWD = link
	c := f.run(t)
	if err := os.Rename(link, link+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(f.cwd), link); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Resolve(f.task("pi", "send")); !errors.Is(err, native.ErrTargetChanged) {
		t.Fatal("原生 cwd 改指其他位置时仍允许发送")
	}
}

func catalogRetry(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	pi.beforeReport = func(context.Context, wire.ReportInput) error {
		if len(pi.pages) == 1 {
			return ierr.ErrProxySend
		}
		return nil
	}
	c := f.run(t)
	if c.Status("pi").Status == "ready" || c.Status("codex").Status != "ready" {
		t.Fatal("未确认前不得切换快照，也不得阻塞另一工具")
	}
	<-time.After(2 * time.Second)
	synctest.Wait()
	if len(pi.pages) != 2 || pi.scans != 1 || c.Status("pi").Status != "ready" {
		t.Fatal("网络失败后须重试当前页")
	}
	first, err := sonic.MarshalString(pi.pages[0])
	if err != nil {
		t.Fatal(err)
	}
	retry, err := sonic.MarshalString(pi.pages[1])
	if err != nil || first != retry {
		t.Fatal("重传必须保持原始内容")
	}
}

func catalogRetryRescan(t *testing.T, finishHistory bool) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	pi.beforeScan = func(context.Context) {
		if pi.scans == 2 {
			pi.snapshot.Sessions[0].Title = "断网前发生变更"
		}
		if pi.scans >= 3 {
			pi.snapshot.Status = "missing"
		}
	}
	var restored atomic.Bool
	accepted := []wire.ReportInput{}
	pi.beforeReport = func(_ context.Context, in wire.ReportInput) error {
		if in.Generation == 1 {
			return nil
		}
		if !restored.Load() {
			return ierr.ErrProxySend
		}
		accepted = append(accepted, in)
		return nil
	}
	c := f.run(t)
	in := f.task("pi", "history")
	if c.Status("pi").Status != "ready" {
		t.Fatal("首轮清单未发布")
	}
	catalogTick()
	if finishHistory {
		if _, err := c.Resolve(in); err != nil {
			t.Fatal(err)
		}
		c.Finish(in)
		synctest.Wait()
	} else {
		catalogTick()
	}
	if pi.scans != 3 || c.Status("pi").Status != "missing" {
		t.Errorf("断网期间仅扫描 %d 次，状态 %q", pi.scans, c.Status("pi").Status)
	}
	if _, err := c.Resolve(in); !errors.Is(err, native.ErrUnsupported) {
		t.Error("工具移除后仍允许旧会话读取")
	}
	restored.Store(true)
	<-time.After(16 * time.Second)
	synctest.Wait()
	if len(accepted) != 1 || accepted[0].Generation != 3 || accepted[0].Status != "missing" {
		t.Fatal("恢复网络后发送了过时清单")
	}
}

func catalogDisable(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	pi := f.tools["pi"]
	pi.beforeScan = func(context.Context) {
		if pi.scans == 2 {
			pi.scanErr = os.ErrPermission
		}
	}
	pi.beforeReport = func(ctx context.Context, in wire.ReportInput) error {
		if in.Status == "degraded" {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	c := f.run(t)
	catalogTick()
	if _, err := c.Resolve(f.task("pi", "send")); err == nil {
		t.Fatal("状态上报阻塞时不应通过旧清单启动任务")
	}
}

func catalogAuth(t *testing.T) {
	t.Helper()
	f := newCatalogCase(t)
	var session wire.Session
	pi := f.tools["pi"]
	pi.beforeScan = func(context.Context) {
		if pi.scans == 2 {
			pi.snapshot.Sessions[0].Title = "待发布标题"
		}
	}
	c := agent.NewCatalog(agent.CatalogInput{
		CWD: f.cwd, BootID: f.BootID, Registration: f.Registration,
		Discover: func(name string) native.Adapter { return f.tools[name] },
		Report: func(ctx context.Context, in wire.ReportInput) (wire.ReportResult, error) {
			if in.Harness == "pi" {
				if in.Generation > 1 {
					<-ctx.Done()
					return wire.ReportResult{}, ierr.ErrUnauthorized
				}
				session = in.Sessions[0]
			}
			return wire.ReportResult{Generation: in.Generation, NextPart: 1, Committed: true}, nil
		},
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	synctest.Wait()
	catalogTick()
	in := wire.TaskInput{
		TaskID: uuid.NewString(), Action: "send", Harness: "pi", MachineID: f.Registration.MachineID,
		WorkspaceID: session.WorkspaceID, SessionID: session.SessionID, Text: f.Prompt,
	}
	if _, err := c.Resolve(in); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	select {
	case err := <-done:
		if !errors.Is(err, ierr.ErrUnauthorized) {
			t.Fatal(err)
		}
	default:
		t.Fatal("取消发布掩盖了身份失效")
	}
}
