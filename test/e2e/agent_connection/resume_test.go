package agentconnection_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/apikey/port"
	"github.com/hcd233/aris-mass/internal/bootstrap/modules"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

//nolint:paralleltest // 构造 JWT 签名器会临时替换全局配置。
func TestAgentResumeAcrossReplicas(t *testing.T) {
	cli := buildAgentCLI(t)
	for _, harness := range []string{"codex", "pi"} {
		for _, lost := range []string{"submitResponse", "pollResponse", "ack4", "allThree"} {
			t.Run(harness+"/"+lost, func(t *testing.T) {
				checkResume(t, newAgentStack(t, harness, agentRedis(t), cli), lost)
			})
		}
		t.Run(harness+"/归档时仍有旧读者", func(t *testing.T) { checkArchivedReader(t, harness, cli) })
		t.Run(harness+"/并行新建", func(t *testing.T) {
			checkConcurrentCreate(t, newAgentStack(t, harness, agentRedis(t), cli))
		})
	}
	t.Run("旧副本遗留的过期目录由心跳自动修复", func(t *testing.T) {
		s := newAgentStack(t, "codex", agentRedis(t), cli)
		ctx := t.Context()
		key := dispatchPrefix + "machine:" + s.task.MachineID
		prior, err := s.client.HGet(ctx, key, "codex:catalog").Result()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.client.HSet(ctx, key, "codex:stale", 1).Err(); err != nil {
			t.Fatal(err)
		}
		// 工具内容未变，不主动调用 Report，等待正常轮询唤醒客户端重新发布。
		s.ready(t)
		if current, err := s.client.HGet(ctx, key, "codex:catalog").Result(); err != nil || current == prior || s.client.HExists(ctx, key, "codex:stale").Val() {
			t.Fatal("目录没有完成换版", current, err)
		}
	})
	t.Run("同名机器和目录", checkAgentIsolation)
	t.Run("更换启动批次与撤销密钥", checkAgentBoot)
	t.Run("停止时仍有旧轮询", func(t *testing.T) { checkAgentShutdown(t, cli) })
	t.Run("共享存储不可用", checkAgentUnavailable)
}

func checkConcurrentCreate(t *testing.T, s *agentStack) {
	t.Helper()
	release := s.hold()
	defer release()
	s.submit(t, s.task, false)
	stream := "/task/stream?id=" + s.task.TaskID
	first := readResume(t, s.a.web(t, stream, nil), true)
	checkRunning(t, s.b, s.task.TaskID)

	in := s.task
	in.SessionID, in.Action, in.Text = "", "create", "另一个问题"
	run := func() string {
		t.Helper()
		in.TaskID = uuid.NewString()
		s.submit(t, in, false)
		events := readResume(t, s.b.web(t, "/task/stream?id="+in.TaskID, nil), false)
		if len(events) == 0 || events[len(events)-1].Type != "done" {
			t.Fatal("第二个会话操作失败", in.Action, events)
		}
		return events[len(events)-1].SessionID
	}
	in.SessionID = run()
	if in.SessionID == "" || in.SessionID == s.task.SessionID {
		t.Fatal("新建会话身份错误")
	}
	in.Action, in.Text, in.Title = "rename", "", "并行改名"
	deadline := time.After(8 * time.Second)
	tick := time.Tick(100 * time.Millisecond)
	for !agentCanRename(t, s.a, in) {
		select {
		case <-deadline:
			t.Fatal("另一个会话仍在生成时，新建会话迟迟未获复核")
		case <-tick:
		}
	}
	if run() != in.SessionID {
		t.Fatal("改名命中了错误会话")
	}
	checkRunning(t, s.b, s.task.TaskID)
	release()
	tail := readResume(t, s.b.web(t, stream+"&after=3", nil), false)
	if len(first) != 3 || len(tail) != 2 || len(s.prompts(t)) != 2 {
		t.Fatal("并行新建干扰了原任务", first, tail)
	}
	checkResumedEvents(t, s.task, slices.Concat(first, tail))
}

func agentCanRename(t *testing.T, a *agentHTTP, in wire.TaskInput) bool {
	t.Helper()
	page := agentCatalog(t, a, in)
	for _, row := range page.Sessions {
		if row.SessionID == in.SessionID {
			return slices.Contains(row.Capabilities, "rename")
		}
	}
	return false
}

func agentCatalog(t *testing.T, a *agentHTTP, in wire.TaskInput) wire.CatalogPage {
	t.Helper()
	machines := agentSuccess[wire.MachineList](t, a.web(t, "/machine/list", nil))
	for _, h := range machines.Machines[0].Harnesses {
		if h.Harness != in.Harness || h.CatalogID == "" {
			continue
		}
		path := "/catalog?part=0&machineId=" + in.MachineID + "&harness=" + in.Harness + "&catalogId=" + h.CatalogID
		body := agentBody(t, a.web(t, path, nil))
		if code, err := sonic.Get(body, "error", "code"); err == nil {
			if n, _ := code.Int64(); n == 10009 {
				return wire.CatalogPage{} // 两次读取之间发布了新版本。
			}
			t.Fatal("清单读取失败", string(body))
		}
		var page wire.CatalogPage
		if err := sonic.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	return wire.CatalogPage{}
}

func checkAgentShutdown(t *testing.T, cli string) {
	t.Helper()
	client := agentRedis(t)
	core, logs := observer.New(zap.InfoLevel)
	original := *logger.Logger()
	*logger.Logger() = *zap.New(core)
	// 等栈中的真实 stop 和两个 API 都退出，再检查已断开客户端看不到的服务端结果。
	t.Cleanup(func() {
		*logger.Logger() = original
		polls := logs.FilterField(zap.String("path", cliAgentPath+"/poll"))
		if polls.FilterField(zap.Int("bizErrorCode", 10009)).Len() == 0 ||
			polls.FilterField(zap.Int("bizErrorCode", 10000)).Len() != 0 {
			t.Error("下线后的在途轮询应返回批次冲突", polls.All())
		}
	})
	s := newAgentStack(t, "codex", client, cli)
	deadline := time.After(5 * time.Second)
	for range time.Tick(20 * time.Millisecond) {
		keys, err := client.Keys(t.Context(), dispatchPrefix+"poll:"+s.task.MachineID+":*").Result()
		if err != nil {
			t.Fatal(err)
		}
		if len(keys) != 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("未进入长轮询")
		default:
		}
	}
}

func checkResume(t *testing.T, s *agentStack, lost string) {
	t.Helper()
	in := s.task
	release := s.hold()
	s.drop(lost)
	s.submit(t, in, lost == "submitResponse" || lost == "allThree")
	id := in.TaskID
	stream := "/task/stream?id=" + id + "&after="
	detail := "/task?id=" + id
	task := agentSuccess[wire.TaskResult](t, s.b.web(t, detail, nil)).Task
	if task == nil || task.TaskID != id || task.SessionID != in.SessionID {
		t.Fatal("副本 B 无法核实 A 的受理结果", task)
	}
	first := readResume(t, s.a.web(t, stream+"0", nil), true)
	if len(first) != 3 || first[2].Text != "重连时" {
		t.Fatal("关页前未实时收到首段", first)
	}
	checkRunning(t, s.b, id)
	release()
	tail := readResume(t, s.b.web(t, stream+"3", nil), false)
	if len(tail) != 2 || tail[0].Seq != 4 || tail[1].Seq != 5 {
		t.Fatal("断点补读", tail)
	}
	all := slices.Concat(first, tail)
	checkResumedEvents(t, in, all)
	other := agentJWT(t, 2, time.Hour)
	for _, replica := range []*agentHTTP{s.a, s.b} {
		full := readResume(t, replica.web(t, stream+"0", nil), false)
		if !bytes.Equal(agentJSON(t, full), agentJSON(t, all)) {
			t.Fatal("全量与续读事件不一致", full)
		}
		agentRejected(t, replica.request(t, webAgentPath+stream+"0", other, "", nil), http.StatusOK, 10003)
	}
	done := agentSuccess[wire.TaskResult](t, s.b.web(t, detail, nil)).Task
	if done == nil || done.LastSeq != 5 || done.State != "succeeded" {
		t.Fatal("未成功收尾", done)
	}
	keys, err := s.client.Keys(t.Context(), dispatchPrefix+"task:*").Result()
	if err != nil || !slices.Equal(keys, []string{dispatchPrefix + "task:" + id}) {
		t.Fatal("任务受理数", keys, err)
	}
	s.checkFaults(t, lost)
	calls := s.prompts(t)
	if len(calls) != 1 || calls[0].Harness != in.Harness || calls[0].ID != "s01" || calls[0].Text != in.Text {
		t.Fatal("原生工具实际收到的调用", calls)
	}
}

func checkResumedEvents(t *testing.T, in wire.TaskInput, all []wire.StreamEvent) {
	t.Helper()
	for i, kind := range []string{"history", "user", "delta", "delta", "done"} {
		if all[i].TaskID != in.TaskID || all[i].Seq != int64(i+1) || all[i].Type != kind {
			t.Fatal("任务、顺序或终态不正确", all[i])
		}
	}
	history := all[0].Messages
	if len(history) != 2 || history[0].Text != "问题" || history[1].Text != "当前回复" {
		t.Fatal("原会话历史错误", history)
	}
	if all[1].Text != in.Text || all[4].SessionID != in.SessionID {
		t.Fatal("会话提问或终态错误", all)
	}
	if all[2].MessageID == "" || all[2].MessageID != all[3].MessageID || all[2].Text+all[3].Text != "重连时跳过了离线期间的消息。" {
		t.Fatal("回答不完整", all[2:4])
	}
}

func checkRunning(t *testing.T, a *agentHTTP, id string) {
	t.Helper()
	task := agentSuccess[wire.TaskResult](t, a.web(t, "/task?id="+id, nil)).Task
	if task == nil || task.State != "running" || task.LastSeq != 3 {
		t.Fatal("读者离开后预期仍在生成", task)
	}
}

func readResume(t *testing.T, resp agentHTTPResult, detach bool) []wire.StreamEvent {
	t.Helper()
	if detach {
		return readEvents(t, resp, 3)
	}
	return readEvents(t, resp, 0)
}

func readEvents(t *testing.T, resp agentHTTPResult, limit int) []wire.StreamEvent {
	t.Helper()
	if resp.Header.Get("Content-Type") != "application/x-ndjson" || resp.StatusCode != http.StatusOK {
		t.Fatalf("流握手失败 %d %s", resp.StatusCode, agentBody(t, resp))
	}
	body := bufio.NewReader(resp.Body)
	events := []wire.StreamEvent{}
	for {
		line, err := body.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return events
		}
		if len(line) == 1 && line[0] == '\n' {
			continue
		}
		var e wire.StreamEvent
		if err != nil || sonic.Unmarshal(line, &e) != nil {
			t.Fatal("无效事件", string(line), err)
		}
		events = append(events, e)
		if len(events) == limit {
			if err := resp.Body.(io.Closer).Close(); err != nil {
				t.Fatal(err)
			}
			return events
		}
	}
}

func checkArchivedReader(t *testing.T, harness, cli string) {
	t.Helper()
	client := agentRedis(t)
	waiting, resume := make(chan struct{}), make(chan struct{})
	releaseReader := sync.OnceFunc(func() { close(resume) })
	var blocked atomic.Bool
	// 卡在 XREAD 已取出正文、API 尚未复核读权限的窗口。
	client.AddHook(afterRedisCommand(func(ctx context.Context, cmd redis.Cmder, _ redis.ProcessHook) error {
		if cmd.Name() != "xread" || !blocked.CompareAndSwap(false, true) {
			return nil
		}
		close(waiting)
		select {
		case <-resume:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}))
	s := newAgentStack(t, harness, client, cli)
	defer releaseReader()
	in := s.task
	s.submit(t, in, false)
	path := "/task/stream?id=" + in.TaskID
	old := s.b.web(t, path, nil)
	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		t.Fatal("旧回放未阻塞")
	}
	agentStream(t, s.a.web(t, path, nil), in.TaskID, 1, 2, 3, 4, 5)
	archived := in
	archived.TaskID, archived.Action, archived.Text = uuid.NewString(), "archive", ""
	agentSuccess[wire.TaskResult](t, s.a.web(t, "/task", agentJSON(t, archived)))
	got := readResume(t, s.a.web(t, "/task/stream?id="+archived.TaskID, nil), false)
	if len(got) != 1 || got[0].Type != "done" {
		t.Fatal("归档失败", got)
	}
	releaseReader()
	if records := readResume(t, old, false); len(records) != 0 {
		t.Fatal("归档后仍发送旧正文", records)
	}
	for _, replica := range []*agentHTTP{s.a, s.b} {
		agentRejected(t, replica.web(t, path, nil), http.StatusOK, 10003)
	}
}

func checkAgentIsolation(t *testing.T) {
	t.Helper()
	s := startAgentStack(t, "codex")
	const adminKey = "sk-HTTP-test-agent-admin"
	for _, a := range []*agentHTTP{s.a, s.b} {
		key := model.ProxyAPIKey{UserID: 2, Name: "admin", Key: adminKey}
		if err := a.db.Create(&key).Error; err != nil {
			t.Fatal(err)
		}
	}
	other := s.machine(t, agentOwnerKey, s.a.jwt)
	admin := s.machine(t, adminKey, agentJWT(t, 2, time.Hour))
	if other.name != s.name || admin.name != s.name || other.task.MachineID == s.task.MachineID {
		t.Fatal("同名设备未独立登记")
	}
	for _, target := range []wire.TaskInput{other.task, admin.task} {
		mixed := s.task
		mixed.WorkspaceID = target.WorkspaceID
		agentRejected(t, s.a.web(t, "/task", agentJSON(t, mixed)), http.StatusOK, 10003)
		mixed = target
		mixed.MachineID = s.task.MachineID
		agentRejected(t, s.b.web(t, "/task", agentJSON(t, mixed)), http.StatusOK, 10003)
	}
	wrong := s.task
	wrong.Harness = "pi"
	agentRejected(t, s.a.web(t, "/task", agentJSON(t, wrong)), http.StatusOK, 10003)
	agentRejected(t, s.a.web(t, "/task", agentJSON(t, admin.task)), http.StatusOK, 10003)
	if len(s.prompts(t))+len(other.prompts(t))+len(admin.prompts(t)) != 0 {
		t.Fatal("错配任务发生了原生调用")
	}
}

func checkAgentBoot(t *testing.T) {
	t.Helper()
	s := startAgentStack(t, "pi")
	old := s.boot(t)
	s.run(t, "stop")
	s.run(t, "start")
	s.ready(t)
	boot := s.boot(t)
	if boot == old {
		t.Fatal("未更换启动批次")
	}
	release := s.hold()
	in := s.task
	s.submit(t, in, false)
	path := "/task/stream?id=" + in.TaskID
	if len(readResume(t, s.a.web(t, path, nil), true)) != 3 {
		t.Fatal("首段缺失")
	}
	stale := wire.EventInput{BootID: old, TaskID: in.TaskID, Events: []wire.Event{{Type: "done", Seq: 4, SessionID: in.SessionID}}}
	agentRejected(t, s.b.request(t, cliAgentPath+"/event", agentOwnerKey, s.device, agentJSON(t, stale)), http.StatusOK, 10009)
	checkRunning(t, s.a, in.TaskID)
	release()
	agentStream(t, s.b.web(t, path+"&after=3", nil), in.TaskID, 4, 5)
	for _, a := range []*agentHTTP{s.a, s.b} {
		revoke := modules.NewRevokeAPIKeyHandler(repository.NewAPIKeyRepository(a.db), s.client)
		cmd := port.RevokeAPIKeyCommand{KeyID: 1, RequesterID: 1, RequesterPermission: enum.PermissionUser}
		if err := revoke.Handle(t.Context(), cmd); err != nil {
			t.Fatal("吊销密钥", err)
		}
	}
	for _, a := range []*agentHTTP{s.a, s.b} {
		poll := wire.PollInput{BootID: boot, PollID: uuid.NewString(), ActiveTaskIDs: []string{}}
		resp := a.request(t, cliAgentPath+"/poll", agentOwnerKey, s.device, agentJSON(t, poll))
		agentRejected(t, resp, http.StatusUnauthorized, 10001)
	}
}

func checkAgentUnavailable(t *testing.T) {
	t.Helper()
	client, server := startAgentRedis(t)
	s := newAgentStack(t, "codex", client, buildAgentCLI(t))
	server.Close()
	for _, a := range []*agentHTTP{s.a, s.b} {
		agentRejected(t, a.web(t, "/task", agentJSON(t, s.task)), http.StatusOK, 10000)
	}
	if len(s.prompts(t)) != 0 {
		t.Fatal("Redis 中断后仍有原生调用")
	}
}
