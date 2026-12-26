package agent_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func TestAgentRunner(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]func(*testing.T){
		"认证失效打断其他任务的收尾退避": func(t *testing.T) {
			t.Helper()
			runnerRevoke(t, false)
		},
		"批次失效打断其他任务的收尾请求": func(t *testing.T) {
			t.Helper()
			runnerRevoke(t, true)
		},
		"任务日志按确认结果记录并安全降级": runnerLog,
		"空载限速和任务释放唤醒":      runnerThrottle,
		"上报期间服务端中断":        runnerServerInterrupted,
		"同会话接续等待旧终态核实":     runnerHandoff,
		"错误确认不能释放后续队列":     runnerAckBounds,
		"在途重试保持原有活动列表":     runnerRetrySnapshot,
		"重新校验目标和原生失败":      runnerFailure,
		"同次领取丢包与满载心跳":      runnerPoll,
		"回执丢失时只重传原批次":      runnerReplay,
		"事件确认不延长租约":        runnerDeadline,
		"租约迟到或缺失不启动":       runnerInvalidLease,
		"主配置消失不得回退旧文件":     runnerConfig,
		"历史实际编码与游标作用域":     runnerHistory,
		"连续退避时不改变领取参数":     runnerBackoff,
		"配置变化只按原身份收尾":      runnerConfigDrain,
		"停止打断轮询和在途事件":      runnerStop,
		"冲突只核对未确认前缀":       runnerConflict,
		"认证失败不得继续执行":       runnerAuth,
		"断网背压中止并记录上限":      runnerPressure,
		"按实际编码限制大小和条数":     runnerBatches,
		"工具快照独立且脱敏":        runnerToolSnapshot,
		"任务总量预留失败终态":       runnerOutputBudget,
		"选模撤回不得启动推理":       runnerModelRejected,
		"读历史不能回送改派":        runnerNoHistoryRoute,
		"本轮改派回送末次展示名":      runnerRoutedModel,
		"已绑定的新建会话也互斥":      runnerBound,
		"服务端提前终结输出":        runnerServerLimit,
		"终态响应丢失与租约撤销并发":    runnerTerminal,
		"短增量跨批次等待慢回执":      runnerDelayedAck,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, test)
		})
	}
}

type pollReply struct {
	out wire.PollResult
	err error
}

type eventReply struct {
	out wire.EventResult
	err error
}

type runnerAdapter struct {
	*catalogAdapter
	onTarget func(native.Target)
	run      func(context.Context, wire.TaskInput, func(wire.Event) error) error
}

func (a runnerAdapter) Run(ctx context.Context, target native.Target, in wire.TaskInput, emit func(wire.Event) error) error {
	if a.onTarget != nil {
		a.onTarget(target)
	}
	return a.run(ctx, in, emit)
}

type runnerCase struct {
	*catalogCase
	paths   config.Paths
	cfg     config.Config
	runner  *agent.Runner
	cancel  context.CancelFunc
	done    chan error
	polls   chan wire.PollInput
	replies chan pollReply
	starts  chan wire.TaskInput
	stopped chan string
	batches chan wire.EventInput
	acks    chan eventReply

	onTarget func(native.Target)
	send     func(context.Context, wire.EventInput) (wire.EventResult, error)
	run      func(context.Context, wire.TaskInput, func(wire.Event) error) error
}

func newRunnerCase(t *testing.T) *runnerCase {
	t.Helper()
	f := &runnerCase{
		catalogCase: newCatalogCase(t),
		paths:       config.Paths{Root: t.TempDir()},
		cfg:         config.Config{Host: "https://local.invalid", APIKey: uuid.NewString()},
		done:        make(chan error, 1), polls: make(chan wire.PollInput, 8), replies: make(chan pollReply),
		starts: make(chan wire.TaskInput, 8), stopped: make(chan string, 8),
		batches: make(chan wire.EventInput, 8), acks: make(chan eventReply),
	}
	if err := config.NewStore(f.paths).Save(t.Context(), f.cfg); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *runnerCase) start(t *testing.T) {
	t.Helper()
	f.startWithEvent(t, f.event)
}

func (f *runnerCase) startWithEvent(
	t *testing.T,
	event func(context.Context, wire.EventInput) (api.EventReceipt, error),
) {
	t.Helper()
	cfg, source, err := config.LoadWithSource(t.Context(), f.paths)
	if err != nil || source != f.paths.ConfigFile() || cfg != f.cfg {
		t.Fatalf("启动配置来源不匹配 %v", err)
	}
	catalog := agent.NewCatalog(agent.CatalogInput{
		BootID: f.BootID, Registration: f.Registration, CWD: f.cwd,
		Discover: func(name string) native.Adapter {
			return runnerAdapter{
				catalogAdapter: f.tools[name], onTarget: f.onTarget,
				run: func(ctx context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
					f.starts <- in
					defer func() { f.stopped <- in.TaskID }()
					if f.run != nil {
						return f.run(ctx, in, emit)
					}
					<-ctx.Done()
					return ctx.Err()
				},
			}
		},
		Report: func(_ context.Context, in wire.ReportInput) (wire.ReportResult, error) {
			return wire.ReportResult{Generation: in.Generation, NextPart: in.Part + 1, Committed: true}, nil
		},
	})
	f.runner = agent.NewRunner(agent.RunnerInput{
		Paths: f.paths, Config: cfg, Source: source, Catalog: catalog, Poll: f.poll, Event: event, Events: f.events,
	})
	ctx, cancel := context.WithCancel(t.Context())
	f.cancel = cancel
	go func() { f.done <- f.runner.Run(ctx); close(f.done) }()
	t.Cleanup(func() { cancel(); <-f.done })
	synctest.Wait()
	if catalog.Status("codex").Status != "ready" || catalog.Status("pi").Status != "ready" {
		t.Fatal("两套模拟工具均应就绪")
	}
}

func (f *runnerCase) poll(ctx context.Context, in wire.PollInput) (wire.PollResult, error) {
	f.polls <- in
	select {
	case reply := <-f.replies:
		return reply.out, reply.err
	case <-ctx.Done():
		return wire.PollResult{}, ctx.Err()
	}
}

func (f *runnerCase) event(ctx context.Context, in wire.EventInput) (api.EventReceipt, error) {
	in.Events = slices.Clone(in.Events)
	f.batches <- in
	if f.send != nil {
		out, err := f.send(ctx, in)
		return api.EventReceipt{EventResult: out}, err
	}
	select {
	case reply := <-f.acks:
		return api.EventReceipt{EventResult: reply.out}, reply.err
	case <-ctx.Done():
		return api.EventReceipt{}, ctx.Err()
	}
}

func (f *runnerCase) task(name string) wire.TaskInput {
	ws := native.WorkspaceID(name, f.cwd)
	return wire.TaskInput{TaskID: uuid.NewString(), Harness: name, Action: "send", MachineID: f.Registration.MachineID,
		WorkspaceID: ws, SessionID: native.SessionID(name, ws, f.ID), Text: "断网测试"}
}

func (f *runnerCase) respond(in *wire.TaskInput, leases ...string) {
	out := wire.PollResult{Task: in, ServerTime: time.Now(), CatalogRevisions: f.Registration.CatalogRevisions, Leases: []wire.Lease{}}
	for _, id := range leases {
		out.Leases = append(out.Leases, wire.Lease{TaskID: id, RemainingMs: 60000})
	}
	f.replies <- pollReply{out: out}
	synctest.Wait()
}

func (f *runnerCase) refresh(t *testing.T) wire.PollInput {
	t.Helper()
	synctest.Wait()
	if len(f.polls) != 1 {
		t.Fatal("写后没有立即请求新版本")
	}
	p := <-f.polls
	if p.Capacity != 0 || len(p.ActiveTaskIDs) != 0 {
		t.Fatal("写后重扫需要一次只取版本的心跳", p)
	}
	f.respond(nil)
	if len(f.polls) != 1 {
		t.Fatal("写后心跳未立即恢复正常领取")
	}
	return p
}

func TestAgentAckTrace(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Trace-Id", traceForLogs)
		_, _ = w.Write([]byte(`{"ackSeq":42,"state":"succeeded"}`))
	}))
	t.Cleanup(srv.Close)
	ack, err := transportClient(t, srv.URL).Event(t.Context(), wire.EventInput{})
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerCase(t)
		read := f.capture(t)
		f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
			return emit(wire.Event{Type: "done", SessionID: in.SessionID, Title: in.Title})
		}
		f.startWithEvent(t, func(context.Context, wire.EventInput) (api.EventReceipt, error) { return ack, nil })
		task := f.task("codex")
		task.Action, task.Title, task.Text = "rename", "private-title", ""
		<-f.polls
		f.respond(&task, task.TaskID)
		synctest.Wait()
		f.cancel()
		<-f.done
		got := read()
		if len(got) != 2 || got[1].Event != "task_failed" || got[1].TraceID != traceForLogs {
			t.Error("out-of-range acknowledgement lost its HTTP trace")
		}
	})
}

func TestAgentTaskTrace(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Trace-Id", traceForLogs)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	_, sendErr := transportClient(t, srv.URL).Event(t.Context(), wire.EventInput{})
	if !errors.Is(sendErr, ierr.ErrBadRequest) {
		t.Fatal("expected a rejected event")
	}
	for _, nativeFailure := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			f := newRunnerCase(t)
			read := f.capture(t)
			f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
				if nativeFailure {
					return native.ErrApprovalRequired
				}
				return emit(wire.Event{Type: "done", SessionID: in.SessionID, Title: in.Title})
			}
			f.start(t)
			task := f.task("codex")
			task.Action, task.Title, task.Text = "rename", "private-title", ""
			<-f.polls
			f.respond(&task, task.TaskID)
			<-f.batches
			f.acks <- eventReply{err: sendErr}
			synctest.Wait()
			f.cancel()
			<-f.done
			got := read()
			if len(got) != 2 || got[1].Event != "task_failed" {
				t.Fatal("missing failure event")
			}
			line := (agent.Renderer{}).Log(got[1])
			if strings.Contains(line, traceForLogs) == nativeFailure {
				t.Errorf("wrong trace ownership for nativeFailure=%v", nativeFailure)
			}
		})
	}
}

func runnerLog(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		failure error
		ack     string
		want    string
	}{
		{nil, "succeeded", ""},
		{nil, "running", "interrupted"},
		{native.ErrApprovalRequired, "failed", "approval_required"},
		{&os.PathError{Op: "open", Path: "private-tool", Err: os.ErrPermission}, "failed", "native_error"},
	} {
		f := newRunnerCase(t)
		read := f.capture(t)
		f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
			if tc.failure != nil {
				return tc.failure
			}
			return emit(wire.Event{Type: "done", SessionID: in.SessionID, Title: in.Title})
		}
		f.start(t)
		task := f.task("codex")
		task.Action, task.Title, task.Text = "rename", "private-title", ""
		<-f.polls
		f.respond(&task, task.TaskID)
		<-f.batches
		if got := read(); len(got) != 1 || got[0].Event != "task_started" || got[0].Tool != "codex" {
			t.Fatalf("确认前不得记录终态: %v", got)
		}
		f.acks <- eventReply{err: ierr.ErrProxySend}
		<-f.batches
		f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: tc.ack}}
		synctest.Wait()
		f.cancel()
		<-f.done
		got := read()
		want := "task_failed"
		if tc.want == "" {
			want = "task_succeeded"
		}
		if len(got) != 2 || got[1].Event != want || got[1].Reason != tc.want || got[1].Tool != "codex" {
			t.Fatalf("终态重复或原因错误: %v", got)
		}
		if got[0].Action != "rename" || got[1].Action != "rename" || got[0].Duration != 0 || got[1].Duration <= 0 {
			t.Fatalf("任务操作或耗时未正确记录: %v", got)
		}
	}
}

// 模拟定时器回调尚未运行：调用方的截止时间已过，但 Done 通知迟到。
type delayedStopDeadline struct {
	context.Context
	at time.Time
}

func (ctx delayedStopDeadline) Deadline() (time.Time, bool) { return ctx.at, true }

func TestAgentStopDeadline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, ".aris")
	if err := os.MkdirAll(filepath.Join(root, "agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	lock := holdLogLock(t, root)
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		ctx := delayedStopDeadline{Context: parent, at: time.Now().Add(100 * time.Millisecond)}
		go func() {
			<-time.After(150 * time.Millisecond)
			_ = lock.Close()
		}()
		if stopped, err := agent.StopWithResult(ctx); stopped || err == nil {
			t.Fatalf("原批次在截止后才释放，仍报告成功: %t %v", stopped, err)
		}
	})
}

func TestAgentStopWithResult(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, ".aris")
	if err := os.MkdirAll(filepath.Join(root, "agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	if stopped, err := agent.StopWithResult(t.Context()); stopped || err != nil {
		t.Fatalf("未运行不应报告已执行停止: %t %v", stopped, err)
	}
	lock := holdLogLock(t, root)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if stopped, err := agent.StopWithResult(ctx); stopped || err == nil {
			t.Fatalf("等待超时仍报告成功: %t %v", stopped, err)
		}
		if _, err := os.Stat(filepath.Join(root, "agent", "stop-"+testLogBoot)); err != nil {
			t.Fatal(err)
		}
		go func() {
			<-time.After(time.Second)
			_ = lock.Close()
		}()
		if stopped, err := agent.StopWithResult(t.Context()); !stopped || err != nil {
			t.Fatalf("未确认停止: %t %v", stopped, err)
		}
	})
}

func runnerPoll(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.start(t)
	first := <-f.polls
	if _, err := uuid.Parse(first.PollID); err != nil || first.Capacity != 2 || first.ActiveTaskIDs == nil || first.BootID != f.BootID {
		t.Fatal("首批轮询格式不符")
	}
	f.replies <- pollReply{err: ierr.ErrProxySend}
	retry := <-f.polls
	if !reflect.DeepEqual(first, retry) {
		t.Fatal("重试更改领取请求")
	}
	one, two := f.task("codex"), f.task("pi")
	f.respond(&one, one.TaskID)
	if start := <-f.starts; start != one {
		t.Fatal("领取内容错误")
	}
	if p := <-f.polls; p.PollID == first.PollID || p.Capacity != 1 || !slices.Equal(p.ActiveTaskIDs, []string{one.TaskID}) {
		t.Fatal("未报告第一项")
	}
	f.respond(&one, one.TaskID)
	if len(f.starts) != 0 {
		t.Fatal("重复执行")
	}
	<-f.polls
	sent := time.Now()
	f.respond(&two, one.TaskID, two.TaskID)
	if start := <-f.starts; start != two || f.runner.Active() != 2 {
		t.Fatal("两个独立会话应可并行")
	}
	for range 8 {
		hb := <-f.polls
		if time.Since(sent) != 15*time.Second || hb.Capacity != 0 || len(hb.ActiveTaskIDs) != 2 ||
			!slices.Contains(hb.ActiveTaskIDs, one.TaskID) || !slices.Contains(hb.ActiveTaskIDs, two.TaskID) {
			t.Fatalf("满载心跳错误 %v", hb)
		}
		sent = time.Now()
		f.respond(nil, one.TaskID, two.TaskID)
	}
	<-f.polls
	f.respond(nil, two.TaskID)
	if len(f.stopped) != 1 || <-f.stopped != one.TaskID {
		t.Fatal("缺少租约应立即取消对应进程")
	}
}

func replayEvents(t *testing.T) []wire.Event {
	t.Helper()
	data, err := os.ReadFile("fixtures/replay.json")
	if err != nil {
		t.Fatal(err)
	}
	var events []wire.Event
	if err := sonic.Unmarshal(data, &events); err != nil {
		t.Fatal(err)
	}
	return events
}

func runnerReplay(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	events := replayEvents(t)
	finish := make(chan struct{})
	f.run = func(ctx context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		for _, event := range events {
			if err := emit(event); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-finish:
			return emit(wire.Event{Type: "done", SessionID: in.SessionID})
		}
	}
	f.start(t)
	task := f.task("codex")
	<-f.polls
	at := time.Now()
	f.respond(&task, task.TaskID)
	initial := <-f.batches
	if time.Since(at) > 50*time.Millisecond || initial.TaskID != task.TaskID || initial.BootID != f.BootID || len(initial.Events) != 4 {
		t.Fatal("未按时合批")
	}
	for i, e := range initial.Events {
		if e.Seq != int64(i+1) || e.Type != events[i].Type {
			t.Fatalf("编号或类型错误 %d", i)
		}
	}
	close(finish)
	synctest.Wait()
	if len(f.batches) != 0 {
		t.Fatal("同一任务同时发出了两个批次")
	}
	f.acks <- eventReply{err: ierr.ErrProxySend}
	if retry := <-f.batches; !reflect.DeepEqual(initial, retry) {
		t.Fatal("丢失确认后篡改批次")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 4, State: "running"}}
	last := <-f.batches
	if len(last.Events) != 1 || last.Events[0].Seq != 5 || last.Events[0].Type != "done" {
		t.Fatal("未释放已确认前缀")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 5, State: "succeeded"}}
	synctest.Wait()
	if f.runner.Active() != 0 {
		t.Fatal("确认终态后仍有活动记录")
	}
	<-f.polls
	<-time.After(119 * time.Second)
	f.respond(nil)
	f.refresh(t)
	<-f.polls
	f.respond(&task, task.TaskID)
	if len(f.starts) != 1 {
		t.Fatal("终态确认后重复生成")
	}
}

func runnerDeadline(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	events := replayEvents(t)
	f.run = func(ctx context.Context, _ wire.TaskInput, emit func(wire.Event) error) error {
		if err := emit(events[0]); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	f.start(t)
	task := f.task("codex")
	<-f.polls
	sent := time.Now()
	<-time.After(4 * time.Second)
	f.respond(&task, task.TaskID)
	<-f.batches
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "running"}}
	if <-f.stopped != task.TaskID || time.Since(sent) != 55*time.Second {
		t.Fatalf("错误续期或从收到响应开始计时 %v", time.Since(sent))
	}
}

func runnerInvalidLease(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.start(t)
	in := f.task("pi")
	<-f.polls
	f.respond(&in)
	in.TaskID = uuid.NewString()
	<-f.polls
	<-time.After(56 * time.Second)
	f.respond(&in, in.TaskID)
	if len(f.starts) != 0 {
		t.Fatal("无有效租约仍执行任务")
	}
}

func runnerConfig(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	legacy := config.Paths{Root: filepath.Join(f.paths.Root, "trace")}
	if err := config.NewStore(legacy).Save(t.Context(), f.cfg); err != nil {
		t.Fatal(err)
	}
	f.start(t)
	<-f.polls
	if err := os.Remove(f.paths.ConfigFile()); err != nil {
		t.Fatal(err)
	}
	if current, err := config.NewStore(f.paths).Load(t.Context()); err != nil || current != f.cfg {
		t.Fatal("原读取命令应兼容旧版")
	}
	task := f.task("codex")
	f.respond(&task, task.TaskID)
	if len(f.starts) != 0 || len(f.done) != 1 || !errors.Is(<-f.done, agent.ErrConfigChanged) {
		t.Fatal("主配置移除后不应按旧文件继续接单")
	}
}

func runnerHistory(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	in := f.task("codex")
	in.Action, in.Text = "history", ""
	msgs := make([]wire.Message, 51)
	for i := range msgs {
		msgs[i] = wire.Message{MessageID: uuid.NewString(), Role: "assistant", Text: "中文", CreatedAt: time.Now()}
	}
	page, err := native.History(in, "branch", msgs)
	if err != nil || len(page.Messages) != 50 || page.Before == nil {
		t.Fatal("历史未分页")
	}
	next := in
	next.Before = *page.Before
	if _, err := native.History(next, "other", msgs); !errors.Is(err, native.ErrHistoryChanged) {
		t.Fatal("游标跨分支")
	}
	next.MachineID = strings.Repeat("c", 64)
	if _, err := native.History(next, "branch", msgs); !errors.Is(err, native.ErrHistoryChanged) {
		t.Fatal("游标跨机器")
	}
	msgs[50].Text = strings.Repeat("🤝\n", 40000)
	f.run = func(_ context.Context, task wire.TaskInput, emit func(wire.Event) error) error {
		history, err := native.History(task, "branch", msgs)
		if err != nil {
			return err
		}
		if err := emit(history); err != nil {
			return err
		}
		return emit(wire.Event{Type: "done", SessionID: task.SessionID})
	}
	f.start(t)
	<-f.polls
	f.respond(&in, in.TaskID)
	batch := <-f.batches
	if len(batch.Events) != 2 || len(batch.Events[0].Messages) != 1 {
		t.Fatal("历史和终态没有立即合批")
	}
	data, err := sonic.Marshal(batch.Events[0])
	s := batch.Events[0].Messages[0].Text
	if err != nil || len(data) > 131072 || !utf8.ValidString(s) || !strings.Contains(s, "截断") {
		t.Fatal("实际历史编码超限或截断无提示")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 2, State: "succeeded"}}
}

func runnerBackoff(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.start(t)
	first := <-f.polls
	for _, secs := range []int{1, 2, 4, 8, 15, 15} {
		sent := time.Now()
		f.replies <- pollReply{err: ierr.ErrTooManyRequests}
		p := <-f.polls
		wait := time.Since(sent)
		ceiling := time.Duration(secs) * time.Second
		if !reflect.DeepEqual(first, p) || wait > ceiling || wait < ceiling*4/5 {
			t.Fatalf("退避 %v 或请求不符", wait)
		}
	}
	f.replies <- pollReply{err: ierr.ErrResourceLocked}
	if !errors.Is(<-f.done, ierr.ErrResourceLocked) || len(f.polls) != 0 {
		t.Fatal("失效批次又重新领取")
	}
}

func runnerConfigDrain(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	read := f.capture(t)
	f.start(t)
	old := f.task("codex")
	<-f.polls
	f.respond(&old, old.TaskID)
	<-f.polls
	next := f.cfg
	next.APIKey = uuid.NewString()
	if err := config.NewStore(f.paths).Save(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	other := f.task("pi")
	f.respond(&other, old.TaskID, other.TaskID)
	if len(f.stopped) != 1 || len(f.starts) != 1 || len(f.batches) != 1 {
		t.Fatal("切换身份后未立即停止")
	}
	b := <-f.batches
	if b.TaskID != old.TaskID || len(b.Events) != 1 || b.Events[0].Reason != "interrupted" {
		t.Fatalf("收尾原因错误 %v", b.Events)
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "interrupted"}}
	if err := <-f.done; !errors.Is(err, agent.ErrConfigChanged) {
		t.Fatal(err)
	}
	got := read()
	if len(got) != 3 || got[0].Event != "task_started" || got[1].Event != "config_changed" ||
		got[2].Event != "task_failed" || got[2].Reason != "interrupted" {
		t.Fatalf("配置切换误报任务结果：%v", got)
	}
}

func (f *runnerCase) stream(t *testing.T) wire.TaskInput {
	t.Helper()
	items := replayEvents(t)
	f.run = func(ctx context.Context, _ wire.TaskInput, emit func(wire.Event) error) error {
		for _, e := range items {
			if err := emit(e); err != nil {
				return err
			}
		}
		<-ctx.Done()
		return ctx.Err()
	}
	f.start(t)
	in := f.task("pi")
	<-f.polls
	f.respond(&in, in.TaskID)
	return in
}

func runnerStop(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	task := f.stream(t)
	<-f.polls
	first := <-f.batches
	f.cancel()
	synctest.Wait()
	if len(f.stopped) != 1 || <-f.stopped != task.TaskID || len(f.batches) != 1 {
		t.Fatal("停止被在途请求阻塞")
	}
	if !reflect.DeepEqual(first, <-f.batches) {
		t.Fatal("收尾时修改了未确认批次")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 4, State: "running"}}
	b := <-f.batches
	if len(b.Events) != 1 || b.Events[0].Type != "error" || b.Events[0].Reason != "interrupted" || b.Events[0].Seq != 5 {
		t.Fatal("未按原编号上报中断")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 5, State: "interrupted"}}
	if err := <-f.done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func runnerConflict(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	task := f.stream(t)
	first := <-f.batches
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 2, State: "running"}}
	if !reflect.DeepEqual((<-f.batches).Events, first.Events[2:]) {
		t.Fatal("错误释放了未确认记录")
	}
	f.acks <- eventReply{err: ierr.ErrResourceLocked}
	if !reflect.DeepEqual((<-f.batches).Events, first.Events[2:3]) {
		t.Fatal("未核对序号 3")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 3, State: "running"}}
	if !reflect.DeepEqual((<-f.batches).Events, first.Events[3:]) {
		t.Fatal("未核对序号 4")
	}
	f.acks <- eventReply{err: ierr.ErrResourceLocked}
	synctest.Wait()
	if len(f.batches) != 0 || len(f.stopped) != 1 || f.runner.Active() != 0 || f.runner.LastIssue() != "interrupted" {
		t.Fatalf("持续冲突错误处置 %s", f.runner.LastIssue())
	}
	f.respond(&task, task.TaskID)
	if len(f.starts) != 1 {
		t.Fatal("冲突后重复生成")
	}
}

func runnerAuth(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.stream(t)
	<-f.polls
	<-f.batches
	f.acks <- eventReply{err: ierr.ErrNoPermission}
	if err := <-f.done; !errors.Is(err, ierr.ErrNoPermission) || len(f.stopped) != 1 || len(f.polls) != 0 || len(f.batches) != 0 {
		t.Fatal("身份失效后应立即退出且不再发事件")
	}
}

func runnerDelayedAck(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		for range 130 {
			if err := emit(wire.Event{Type: "delta", MessageID: "response", Text: "x"}); err != nil {
				return err
			}
		}
		return emit(wire.Event{Type: "done", SessionID: in.SessionID})
	}
	f.start(t)
	in := f.task("pi")
	<-f.polls
	f.respond(&in, in.TaskID)
	<-time.After(3 * time.Second)
	synctest.Wait()
	if len(f.stopped) != 1 || len(f.batches) != 1 {
		t.Fatal("未达字节预算的短增量不应中断、重试或阻塞原生任务")
	}
	var seq int64
	for seq < 131 {
		batch := <-f.batches
		if len(batch.Events) == 0 || len(batch.Events) > 64 {
			t.Fatal("批次数量越界", len(batch.Events))
		}
		state := "running"
		for _, e := range batch.Events {
			seq++
			if e.Seq != seq || seq <= 130 && e.Type != "delta" || seq == 131 && e.Type != "done" {
				t.Fatal("回执延迟时增量丢失或提前终止", e)
			}
			if e.Type == "done" {
				state = "succeeded"
			}
		}
		f.acks <- eventReply{out: wire.EventResult{AckSeq: seq, State: state}}
	}
}

func runnerPressure(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	total := make(chan int, 1)
	f.run = func(_ context.Context, _ wire.TaskInput, emit func(wire.Event) error) error {
		delta := wire.Event{Type: "delta", MessageID: "response", Text: strings.Repeat("a", 32<<10)}
		size := 0
		defer func() { total <- size }()
		for range 40 {
			if err := emit(delta); err != nil {
				return err
			}
			size += len(delta.Text)
		}
		return nil
	}
	f.start(t)
	task := f.task("codex")
	<-f.polls
	f.respond(&task, task.TaskID)
	n := <-total
	if n > 1048576 || n == 0 {
		t.Fatalf("断网时继续接收 %d 字节", n)
	}
	<-time.After(3 * time.Second)
	synctest.Wait()
	if f.runner.LastIssue() != "output_limit" || f.runner.Active() != 0 {
		t.Fatalf("持续背压时未保留原因 %s", f.runner.LastIssue())
	}
}

func runnerNoHistoryRoute(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		if err := emit(wire.Event{Type: "history", Messages: []wire.Message{}}); err != nil {
			return err
		}
		return emit(wire.Event{Type: "done", SessionID: in.SessionID, RoutedModel: "C"})
	}
	f.start(t)
	in := f.task("pi")
	in.Action, in.Text = "history", ""
	<-f.polls
	f.respond(&in, in.TaskID)
	batch := <-f.batches
	if len(batch.Events) != 2 || batch.Events[1].RoutedModel != "" {
		t.Error("只有生成任务允许改派")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 2, State: "succeeded"}}
}

func runnerRoutedModel(t *testing.T) {
	t.Helper()
	for _, success := range []bool{true, false} {
		f := newRunnerCase(t)
		f.onTarget = func(target native.Target) {
			if target.RecordRoutedModel != nil {
				target.RecordRoutedModel("B")
				target.RecordRoutedModel("C")
			}
		}
		f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
			if !success {
				return ierr.New(ierr.ErrInternal, "PRIVATE_CANARY")
			}
			return emit(wire.Event{Type: "done", SessionID: in.SessionID})
		}
		f.start(t)
		in := f.task("codex")
		<-f.polls
		f.respond(&in, in.TaskID)
		batch := <-f.batches
		state := "succeeded"
		if !success {
			state = "failed"
		}
		f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: state}}
		synctest.Wait()
		if len(batch.Events) != 1 || batch.Events[0].RoutedModel != "C" || (batch.Events[0].Type == "done") != success {
			t.Error("改派结果须随本轮真实终态返回")
		}
		if !success && (batch.Events[0].Reason != "native_error" || f.runner.LastIssue() != "native_error") {
			t.Error("不得回传错误原文或写入状态")
		}
		f.cancel()
		<-f.done
	}
}

func runnerModelRejected(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(context.Context, wire.TaskInput, func(wire.Event) error) error { return nil }
	f.start(t)
	in := f.task("codex")
	in.ModelKey, in.Effort = "withdrawn", "high"
	<-f.polls
	f.respond(&in, in.TaskID)
	batch := <-f.batches
	if len(f.starts) != 0 || len(batch.Events) != 1 || batch.Events[0].Reason != "target_changed" {
		t.Error("未验证目标已撤销的选模，或错误地交付了提示词")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "failed"}}
}

func runnerToolSnapshot(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		input := "--token PRIVATE_CANARY"
		tool := wire.Part{Type: "tool", ID: "part-a", CallID: "a", Name: "read", Phase: "started", Input: &input}
		for _, id := range []string{"a", "b", "b", "a"} {
			tool.CallID, tool.ID = id, "part-"+id
			if tool.Phase == "finished" {
				tool.Output = &id
			}
			if err := emit(wire.Event{Type: "part", MessageID: "m", Op: "put", Part: &tool}); err != nil {
				return err
			}
			if id == "b" {
				tool.Phase = "finished"
			}
		}
		input = "PRIVATE_CANARY"
		return emit(wire.Event{Type: "done", SessionID: in.SessionID, RoutedModel: "https://PRIVATE_CANARY"})
	}
	f.start(t)
	in := f.task("codex")
	<-f.polls
	f.respond(&in, in.TaskID)
	batch := <-f.batches
	raw, err := sonic.Marshal(batch)
	if err != nil || len(batch.Events) != 5 || strings.Contains(string(raw), "PRIVATE_CANARY") {
		t.Error("队列泄露可变输入或未清洗的改派名")
	} else {
		for i, id := range []string{"a", "b", "b", "a"} {
			p := batch.Events[i].Part
			if p == nil || !p.Redacted || p.CallID != id || p.ID != "part-"+id || (p.Phase == "started") != (i < 2) {
				t.Error("同名工具的独立快照被覆盖或重排")
			}
		}
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 5, State: "succeeded"}}
}

func TestAgentDetailBudget(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := newRunnerCase(t)
		f.send = func(_ context.Context, batch wire.EventInput) (wire.EventResult, error) {
			last := batch.Events[len(batch.Events)-1]
			state := "running"
			switch last.Type {
			case "done":
				state = "succeeded"
			case "error":
				state = "failed"
			}
			return wire.EventResult{AckSeq: last.Seq, State: state}, nil
		}
		f.run = emitEscapedDetails
		f.start(t)
		in := f.task("codex")
		<-f.polls
		f.respond(&in, in.TaskID)
		var total int
		tail := []wire.Event{}
		for {
			batch := <-f.batches
			for _, event := range batch.Events {
				raw, err := sonic.Marshal(wire.StreamEvent{TaskID: in.TaskID, Event: event})
				if err != nil {
					t.Fatal(err)
				}
				total += len(raw)
				if event.Seq == 256 && (8<<20)-1024-total != 65536 {
					t.Fatal("预留终态后应恰剩 65536 字节")
				}
				if event.Seq > 256 {
					tail = append(tail, event)
				}
			}
			last := batch.Events[len(batch.Events)-1]
			if last.Type == "error" {
				t.Fatalf("可省略的转义详情不应终止任务: %s", last.Reason)
			}
			if last.Type == "done" {
				break
			}
		}
		if total > 8<<20 || len(tail) != 3 || tail[0].Seq != 257 || tail[1].Text != "继续" || tail[2].Seq != 259 {
			t.Fatal("省略详情后应连续发送正文与成功终态且不超额")
		}
		p := tail[0].Part
		if p == nil || p.CallID != "call" || p.Phase != "finished" || !p.Truncated || p.Input != nil || p.Output != nil {
			t.Fatal("仅应省略工具详情，保留工具身份与状态")
		}
	})
}

func emitEscapedDetails(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
	// 按真实回放帧扣除各序号的 JSON 开销，均匀填满 256 条前缀。
	remaining := (8 << 20) - 1024 - 65536
	for i := range 256 {
		delta := wire.Event{Type: "delta", MessageID: "m", Seq: int64(i + 1), Text: "x"}
		raw, err := sonic.Marshal(wire.StreamEvent{TaskID: in.TaskID, Event: delta})
		if err != nil {
			return err
		}
		size := remaining / (256 - i)
		remaining -= size
		delta.Seq, delta.Text = 0, strings.Repeat("x", size-len(raw)+1)
		if err := emit(delta); err != nil {
			return err
		}
	}
	detail := strings.Repeat(`\`, 16384)
	tool := wire.Part{
		Type: "tool", ID: "tool", CallID: "call", Name: "read", Phase: "finished", Input: &detail, Output: &detail,
	}
	if err := emit(wire.Event{Type: "part", MessageID: "m", Op: "put", Part: &tool}); err != nil {
		return err
	}
	if err := emit(wire.Event{Type: "delta", MessageID: "m", Text: "继续"}); err != nil {
		return err
	}
	return emit(wire.Event{Type: "done", SessionID: in.SessionID})
}

func runnerOutputBudget(t *testing.T) {
	t.Helper()
	for _, size := range []int{1, 32 << 10} {
		checkOutputBudget(t, size)
	}
}

func checkOutputBudget(t *testing.T, size int) {
	t.Helper()
	f := newRunnerCase(t)
	// 只测每次已确认的回放，取消时未确认批次的重传由 runnerReplay 单测覆盖。
	f.send = func(_ context.Context, batch wire.EventInput) (wire.EventResult, error) {
		last := batch.Events[len(batch.Events)-1]
		state := "running"
		if last.Type == "error" {
			state = "failed"
		}
		return wire.EventResult{AckSeq: last.Seq, State: state}, nil
	}
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		text := strings.Repeat("x", size)
		for range min(16500, (9<<20)/size) {
			if err := emit(wire.Event{Type: "delta", MessageID: "response", Text: text}); err != nil {
				return err
			}
		}
		return emit(wire.Event{Type: "done", SessionID: in.SessionID})
	}
	f.start(t)
	in := f.task("codex")
	<-f.polls
	f.respond(&in, in.TaskID)
	var count int64
	var total int
	for {
		batch := <-f.batches
		for _, event := range batch.Events {
			count++
			raw, err := sonic.Marshal(wire.StreamEvent{TaskID: in.TaskID, Event: event})
			total += len(raw)
			if err != nil || event.Seq != count || total > 8<<20 || count > 16384 {
				t.Fatalf("任务超额或跳号: 字节 %d 期望序号 %d 实际 %d 首序号 %d", total, count, event.Seq, batch.Events[0].Seq)
			}
		}
		last := batch.Events[len(batch.Events)-1]
		if last.Type == "error" {
			if last.Reason != "output_limit" || size == 1 && count != 16384 || size > 1 && total < 7<<20 {
				t.Fatal("未在接近预算时正常收尾")
			}
			break
		}
		if last.Type == "done" {
			t.Fatal("超额任务不应报告成功")
		}
	}
	f.cancel()
	<-f.done
}

func runnerBatches(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		for range 130 {
			if err := emit(wire.Event{Type: "delta", MessageID: "response", Text: "x"}); err != nil {
				return err
			}
		}
		if err := native.EmitDelta("response", strings.Repeat("🍒\x01", 150000), emit); err != nil {
			return err
		}
		return emit(wire.Event{Type: "done", SessionID: in.SessionID})
	}
	f.start(t)
	in := f.task("codex")
	<-f.polls
	f.respond(&in, in.TaskID)
	var seq int64
	var text strings.Builder
	for {
		batch := <-f.batches
		raw, err := sonic.Marshal(batch)
		if err != nil || len(raw) > 262144 || len(batch.Events) > 64 || len(batch.Events) == 0 {
			t.Fatal("批次超限或缺失")
		}
		for _, e := range batch.Events {
			seq++
			if seq != e.Seq || !utf8.ValidString(e.Text) {
				t.Fatal("断号或 UTF-8 损坏")
			}
			text.WriteString(e.Text)
		}
		last := batch.Events[len(batch.Events)-1]
		if last.Type == "done" {
			f.acks <- eventReply{out: wire.EventResult{AckSeq: seq, State: "succeeded"}}
			break
		}
		if last.Type != "delta" {
			t.Fatal("上报失败")
		}
		f.acks <- eventReply{out: wire.EventResult{AckSeq: seq, State: "running"}}
	}
	if text.String() != strings.Repeat("x", 130)+strings.Repeat("🍒\x01", 150000) {
		t.Fatal("重组后原文不一致")
	}
}

func runnerBound(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	other := f.task("codex")
	f.run = func(ctx context.Context, _ wire.TaskInput, emit func(wire.Event) error) error {
		if err := emit(wire.Event{Type: "bound", SessionID: other.SessionID}); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	f.start(t)
	first := f.task("codex")
	first.SessionID, first.Action = "", "create"
	<-f.polls
	f.respond(&first, first.TaskID)
	<-f.polls
	f.respond(&other, first.TaskID, other.TaskID)
	if len(f.starts) != 1 || len(f.batches) != 1 {
		t.Fatal("已绑定目标被重复占用")
	}
	b := <-f.batches
	if b.TaskID != other.TaskID || len(b.Events) != 1 || b.Events[0].Reason != "busy" {
		t.Fatal("同一目标应报告占用")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "failed"}}
}

func runnerServerLimit(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.stream(t)
	<-f.batches
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 3, State: "failed"}}
	synctest.Wait()
	if len(f.stopped) != 1 || len(f.batches) != 0 || f.runner.LastIssue() != "output_limit" {
		t.Fatal("服务端主动终结后继续执行")
	}
}

func runnerServerInterrupted(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.stream(t)
	<-f.batches
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 3, State: "interrupted"}}
	synctest.Wait()
	if len(f.stopped) != 1 || len(f.batches) != 0 || f.runner.LastIssue() != "interrupted" {
		t.Fatal("服务端中断不应误报输出超限")
	}
}

func runnerTerminal(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		return emit(wire.Event{Type: "done", SessionID: in.SessionID})
	}
	f.start(t)
	task := f.task("codex")
	task.Action, task.Text = "archive", ""
	<-f.polls
	f.respond(&task, task.TaskID)
	<-f.polls
	first := <-f.batches
	f.acks <- eventReply{err: ierr.ErrProxySend}
	f.respond(nil)
	if len(f.batches) != 1 || !reflect.DeepEqual(first, <-f.batches) {
		t.Fatal("撤销租约时没有核对原终态")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "succeeded"}}
	synctest.Wait()
	if len(f.batches) != 0 || f.runner.Active() != 0 || len(f.starts) != 1 || f.runner.LastIssue() != "" {
		t.Fatal("已确认终态仍被当作中断")
	}
	f.refresh(t)
}

func runnerHandoff(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	first, next := f.task("codex"), f.task("codex")
	first.Action, first.Text, first.Title = "rename", "", "changed"
	f.run = func(ctx context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		if in.Action == "rename" {
			return emit(wire.Event{Type: "done", SessionID: in.SessionID, Title: in.Title})
		}
		<-ctx.Done()
		return ctx.Err()
	}
	f.start(t)
	<-f.polls
	f.respond(&first, first.TaskID)
	<-f.polls
	old := <-f.batches
	f.acks <- eventReply{err: ierr.ErrProxySend}
	// 服务端确认改名后可立即交付同目标的后续操作，同时不再返回旧租约。
	f.respond(&next, next.TaskID)
	if len(f.batches) != 1 || !reflect.DeepEqual(old, <-f.batches) || len(f.starts) != 1 {
		t.Fatal("旧确认仍在途时错误启动或拒绝后续任务")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "succeeded"}}
	synctest.Wait()
	if len(f.starts) != 2 || f.runner.Active() != 1 || len(f.batches) != 0 {
		t.Fatal("旧终态确认后应只执行下一项")
	}
}

func runnerAckBounds(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.stream(t)
	<-f.batches
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 5, State: "running"}}
	synctest.Wait()
	if len(f.stopped) != 1 || len(f.batches) != 0 || f.runner.Active() != 0 || f.runner.LastIssue() != "interrupted" {
		t.Fatal("越界确认应终止本机生成")
	}
}

func runnerRetrySnapshot(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(_ context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		return emit(wire.Event{Type: "done", SessionID: in.SessionID})
	}
	task := f.task("pi")
	task.Action, task.Text = "archive", ""
	f.start(t)
	<-f.polls
	f.respond(&task, task.TaskID)
	p := <-f.polls
	<-f.batches
	f.replies <- pollReply{err: ierr.ErrProxySend}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "succeeded"}}
	retry := <-f.polls
	if len(p.ActiveTaskIDs) != 1 || !reflect.DeepEqual(p, retry) || f.runner.Active() != 0 {
		t.Fatal("已释放任务改变了在途轮询重试")
	}
	f.respond(nil)
	heartbeat := <-f.polls
	f.replies <- pollReply{err: ierr.ErrProxySend}
	synctest.Wait()
	if len(f.polls) != 0 {
		t.Fatal("写后心跳重试未退避")
	}
	<-time.After(time.Second)
	retry = f.refresh(t)
	if !reflect.DeepEqual(heartbeat, retry) || heartbeat.PollID == p.PollID {
		t.Fatal("写后心跳重试更改请求或复用旧轮询")
	}
	if next := <-f.polls; len(next.ActiveTaskIDs) != 0 || next.Capacity != 2 || next.PollID == p.PollID {
		t.Fatal("未发起新的空闲轮询")
	}
	f.respond(nil)
	if len(f.polls) != 0 {
		t.Fatal("单次重扫心跳不应引起空闲忙轮询")
	}
}

func runnerFailure(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	f.run = func(context.Context, wire.TaskInput, func(wire.Event) error) error { return native.ErrApprovalRequired }
	f.start(t)
	in := f.task("codex")
	in.MachineID = strings.Repeat("b", 64)
	<-f.polls
	f.respond(&in, in.TaskID)
	b := <-f.batches
	if len(f.starts) != 0 || len(b.Events) != 1 || b.Events[0].Reason != "target_changed" {
		t.Fatal("未复核本机目标")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "failed"}}
	synctest.Wait()
	in = f.task("pi")
	<-f.polls
	f.respond(&in, in.TaskID)
	b = <-f.batches
	if len(f.starts) != 1 || len(b.Events) != 1 || b.Events[0].Reason != "approval_required" {
		t.Fatal("原生审批失败不应被误判为 API 认证失败")
	}
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "failed"}}
	synctest.Wait()
	if len(f.done) != 0 || len(f.batches) != 0 || f.runner.Active() != 0 {
		t.Fatal("原生失败只需一次终态")
	}
}

// 双任务中先让 A 的租约失效。旧身份仍可用时 A 进入限时收尾，随后由 B 或 poll 撤销整个批次。
func runnerRevoke(t *testing.T, pollFails bool) {
	t.Helper()
	f := newRunnerCase(t)
	events := replayEvents(t)
	first, second := f.task("codex"), f.task("pi")
	second.Action, second.Title, second.Text = "rename", "renamed", ""
	release := make(chan struct{})
	f.run = func(ctx context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		if in.TaskID == second.TaskID {
			return emit(wire.Event{Type: "done", SessionID: in.SessionID, Title: in.Title})
		}
		for _, event := range events {
			if err := emit(event); err != nil {
				return err
			}
		}
		<-ctx.Done()
		return ctx.Err()
	}
	var sends int
	f.send = func(ctx context.Context, in wire.EventInput) (wire.EventResult, error) {
		if in.TaskID == first.TaskID {
			sends++
			if sends > 1 && !pollFails {
				return wire.EventResult{}, ierr.ErrProxySend
			}
			<-ctx.Done()
			return wire.EventResult{}, ctx.Err()
		}
		select {
		case <-ctx.Done():
			return wire.EventResult{}, ctx.Err()
		case <-release:
		}
		if pollFails {
			return wire.EventResult{AckSeq: 1, State: "succeeded"}, nil
		}
		return wire.EventResult{}, ierr.ErrUnauthorized
	}
	f.start(t)
	<-f.polls
	f.respond(&first, first.TaskID)
	<-f.polls
	f.respond(&second, first.TaskID, second.TaskID)
	<-f.polls
	f.respond(nil, second.TaskID)
	if sends != 2 {
		t.Fatalf("预期首项已进入第二次发送，实际 %d", sends)
	}
	at := time.Now()
	close(release)
	want := ierr.ErrUnauthorized
	if pollFails {
		want = ierr.ErrResourceLocked
		<-f.polls
		f.replies <- pollReply{err: want}
	}
	if err := <-f.done; !errors.Is(err, want) {
		t.Fatalf("退出原因错误 %v", err)
	}
	if sends != 2 || time.Since(at) != 0 {
		t.Fatalf("身份撤销后首项仍在收尾，发送 %d 次，延迟 %v", sends, time.Since(at))
	}
}

func runnerThrottle(t *testing.T) {
	t.Helper()
	f := newRunnerCase(t)
	first, second := f.task("codex"), f.task("pi")
	second.Action, second.Title, second.Text = "rename", "renamed", ""
	release := make(chan struct{})
	f.run = func(ctx context.Context, in wire.TaskInput, emit func(wire.Event) error) error {
		if in.TaskID == first.TaskID {
			if err := emit(wire.Event{Type: "history", Messages: []wire.Message{}}); err != nil {
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return emit(wire.Event{Type: "done", SessionID: in.SessionID, Title: in.Title})
		}
	}
	f.start(t)
	<-f.polls
	f.respond(&first, first.TaskID)
	<-f.polls
	f.respond(&second, first.TaskID, second.TaskID)
	for range 2 {
		<-f.batches
		f.acks <- eventReply{err: ierr.ErrResourceLocked}
	}
	// 服务端仍将 A 计入运行数，可能连续立即空返回，直至其服务端租约失效。
	p := <-f.polls
	if p.Capacity != 1 || !slices.Equal(p.ActiveTaskIDs, []string{second.TaskID}) {
		t.Fatal("持续冲突后未释放本机容量")
	}
	for range 2 {
		at := time.Now()
		f.respond(nil, second.TaskID)
		if len(f.polls) != 0 {
			t.Fatal("提前空返回后立即重复轮询")
		}
		<-f.polls
		if time.Since(at) != 15*time.Second {
			t.Fatalf("提前空返回的心跳间隔 %v", time.Since(at))
		}
	}
	<-time.After(15 * time.Second)
	f.respond(nil, second.TaskID)
	if len(f.polls) != 1 {
		t.Fatal("正常长轮询结束后不应再等待一个周期")
	}
	<-f.polls
	f.respond(nil, second.TaskID)
	close(release)
	<-f.batches
	f.acks <- eventReply{out: wire.EventResult{AckSeq: 1, State: "succeeded"}}
	synctest.Wait()
	f.refresh(t)
	if len(f.polls) != 1 || (<-f.polls).Capacity != 2 {
		t.Fatal("第二项结束未立即唤醒轮询")
	}
}
