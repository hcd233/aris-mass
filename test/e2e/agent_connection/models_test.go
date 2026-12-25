package agentconnection_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/logger"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

//nolint:paralleltest // 两个真实路由实例共用测试 JWT 签名配置。
func TestAgentModelRoundTrip(t *testing.T) {
	for _, harness := range []string{"codex", "pi"} {
		t.Run(harness, func(t *testing.T) {
			core, logs := observer.New(zap.InfoLevel)
			original := *logger.Logger()
			*logger.Logger() = *zap.New(core)
			t.Cleanup(func() { *logger.Logger() = original })
			s := startAgentStack(t, harness)
			if old := agentCatalog(t, s.a, s.task); old.ModelSelection || len(old.Sessions) != 1 {
				t.Fatal("旧工具明确不支持枚举，不应发布选模能力")
			}
			s.enableModels(t)
			checkModelRoundTrip(t, s)
			status, err := os.ReadFile(filepath.Join(s.home, ".aris", "agent", "status.json"))
			if err != nil {
				t.Fatal(err)
			}
			var captured bytes.Buffer
			captured.Write(status)
			captured.WriteString(s.run(t, "status"))
			if logs.Len() == 0 {
				t.Fatal("未捕获到受测 API 日志")
			}
			for _, entry := range logs.All() {
				captured.WriteString(entry.Message)
				captured.Write(agentJSON(t, entry.ContextMap()))
			}
			assertPublic(t, captured.Bytes())
			for _, secret := range []string{agentOwnerKey, s.a.jwt, s.device, "并行读取", "公开思考", "first.txt", "份结果"} {
				if bytes.Contains(captured.Bytes(), []byte(secret)) {
					t.Fatal("访问日志或 CLI 状态包含凭据或消息详情")
				}
			}
		})
	}
}

func (s *agentStack) enableModels(t *testing.T) {
	t.Helper()
	s.run(t, "stop")
	if err := os.WriteFile(filepath.Join(s.home, "models"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.run(t, "start")
	s.ready(t)
}

func checkModelRoundTrip(t *testing.T, s *agentStack) {
	t.Helper()
	page := agentCatalog(t, s.b, s.task)
	if !page.ModelSelection || len(page.Models) < 2 {
		t.Fatal("v2 设备未发布可选模型", s.harness)
	}
	assertPublic(t, agentJSON(t, page))
	a, b := page.Models[0], page.Models[1]
	if a.Key == b.Key || !slices.Contains(b.Efforts, "high") {
		t.Fatal("选模绑定或档位缺失")
	}
	var turns []wire.TaskInput
	raw, err := os.ReadFile("fixtures/requests/models.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := sonic.Unmarshal(raw, &turns); err != nil || len(turns) != 4 {
		t.Fatal("选模请求夹具不完整", err)
	}
	for i := range turns {
		turns[i].TaskID = uuid.NewString()
		turns[i].MachineID, turns[i].WorkspaceID = s.task.MachineID, s.task.WorkspaceID
		turns[i].Harness = s.harness
	}
	turns[0].ModelKey, turns[1].ModelKey = a.Key, b.Key
	created := createWithLostReceipts(t, s, turns[0])
	for i := range turns {
		if turns[i].Action == "send" {
			turns[i].SessionID = created
		}
	}
	waitChoice(t, s, turns[0], created)
	checkToolReplay(t, s, turns[1])
	row := waitChoice(t, s, turns[1], created)
	// 第三轮从副本 B 的已确认偏好构造，不能把 Codex 改派到的 C 当成 B。
	turns[2].ModelKey, turns[2].Effort = row.ModelKey, row.Effort
	events := modelEvents(t, s, turns[2])
	if events[0].Type != "history" || events[len(events)-1].Type != "done" {
		t.Fatal("第三轮未在原会话完成")
	}
	checkToolHistory(t, events[0].Messages)
	checkModelCalls(t, s.harness, s.prompts(t))
	checkModelReconnect(t, s, turns[2])
	turns[3].ModelKey, turns[3].Effort = row.ModelKey, row.Effort
	if err := os.WriteFile(filepath.Join(s.home, "withdraw-high"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	failed := modelEvents(t, s, turns[3])
	last := failed[len(failed)-1]
	if failed[0].Type != "history" || last.Type != "error" || last.Reason != "target_changed" {
		t.Fatal("受理后执行进程撤档，预期拒绝推理", last.Type, last.Reason)
	}
	checkModelCalls(t, s.harness, s.prompts(t))
}

func waitChoice(t *testing.T, s *agentStack, in wire.TaskInput, id string) wire.Session {
	t.Helper()
	deadline := time.After(10 * time.Second)
	tick := time.Tick(100 * time.Millisecond)
	for {
		page := agentCatalog(t, s.b, in)
		for _, row := range page.Sessions {
			if row.SessionID != id || !slices.Contains(row.Capabilities, "send") {
				continue
			}
			if row.ModelKey != in.ModelKey || row.Effort != in.Effort || row.FollowNative {
				t.Fatal("原会话偏好与请求不一致", row.ModelKey, row.Effort)
			}
			return row
		}
		select {
		case <-deadline:
			t.Fatal("原会话未重新开放续聊")
		case <-tick:
		}
	}
}

func createWithLostReceipts(t *testing.T, s *agentStack, in wire.TaskInput) string {
	t.Helper()
	release := s.hold()
	defer release()
	s.drop("allThree")
	s.submit(t, in, true)
	path := "/task/stream?id=" + in.TaskID
	first := readResume(t, s.a.web(t, path, nil), true)
	if len(first) != 3 || first[0].Type != "bound" || first[1].Text != in.Text {
		t.Fatal("新建未绑定或首段缺失")
	}
	checkRunning(t, s.b, in.TaskID)
	release()
	tail := readResume(t, s.b.web(t, path+"&after=3", nil), false)
	if len(tail) != 2 || tail[1].Type != "done" || tail[1].SessionID != first[0].SessionID {
		t.Fatal("新建跨实例断点或终态错误")
	}
	if first[2].Part == nil || tail[0].Part == nil || first[2].Part.Text+tail[0].Part.Text != "重连时跳过了离线期间的消息。" {
		t.Fatal("显式选模未收到完整正文块")
	}
	s.checkFaults(t, "allThree")
	return first[0].SessionID
}

func modelEvents(t *testing.T, s *agentStack, in wire.TaskInput) []wire.StreamEvent {
	t.Helper()
	s.submit(t, in, false)
	events := readResume(t, s.b.web(t, "/task/stream?id="+in.TaskID, nil), false)
	if len(events) == 0 {
		t.Fatal("未读到任务事件", in.Action)
	}
	assertPublic(t, agentJSON(t, events))
	return events
}

func checkToolReplay(t *testing.T, s *agentStack, in wire.TaskInput) {
	t.Helper()
	release := s.hold()
	defer release()
	s.submit(t, in, false)
	path := "/task/stream?id=" + in.TaskID
	first := readEvents(t, s.a.web(t, path, nil), 6)
	if len(first) != 6 || first[0].Type != "history" || first[1].Text != in.Text {
		t.Fatal("第二轮未在原会话返回历史、提问与两次工具开始", len(first))
	}
	release()
	tail := readResume(t, s.b.web(t, path+"&after=6", nil), false)
	all := slices.Concat(first, tail)
	for i, event := range all {
		if event.Seq != int64(i+1) || event.TaskID != in.TaskID {
			t.Fatal("断点后漏帧、重复或串任务", i)
		}
	}
	full := readResume(t, s.a.web(t, path, nil), false)
	assertPublic(t, agentJSON(t, all))
	if !bytes.Equal(agentJSON(t, all), agentJSON(t, full)) {
		t.Fatal("跨实例断点与从零回放不一致")
	}
	last := all[len(all)-1]
	if last.Type != "done" || last.SessionID != in.SessionID {
		t.Fatal("第二轮未完成", last.Type, last.Reason)
	}
	if in.Harness == "codex" && last.RoutedModel != "实际 C" {
		t.Fatal("未报告本轮原生改派")
	}
	checkToolParts(t, in.Harness, first, tail)
}

func checkToolParts(t *testing.T, harness string, first, tail []wire.StreamEvent) {
	t.Helper()
	if len(tail) != 4 || tail[2].Part == nil || tail[2].Part.Text != "读取完毕" {
		t.Fatal("倒序工具完成后缺少正文或多发事件", len(tail))
	}
	if first[2].Part == nil || first[2].Part.Text != "读取文件" {
		t.Fatal("工具前正文缺失")
	}
	thinking := first[3].Part
	if thinking == nil || thinking.Type != "reasoning" || thinking.Text != "公开思考" ||
		thinking.Summary != (harness == "codex") {
		t.Fatal("未按原生能力区分公开思考和摘要")
	}
	for i := range 2 {
		begin, end := first[4+i], tail[1-i]
		if begin.Part == nil || end.Part == nil || begin.Part.Phase != "started" || end.Op != "put" {
			t.Fatal("未成对收到开始、结束", i)
		}
		if begin.MessageID != end.MessageID || begin.Part.ID != end.Part.ID || begin.Part.CallID != end.Part.CallID {
			t.Fatal("倒序完成错配", i)
		}
		checkTool(t, *end.Part, i)
	}
	if first[4].Part.CallID == first[5].Part.CallID || first[4].Part.ID == first[5].Part.ID {
		t.Fatal("同名调用共享了身份")
	}
}

func checkTool(t *testing.T, p wire.Part, i int) {
	t.Helper()
	if p.Type != "tool" || p.Name != "read" || p.Phase != "finished" || p.CallID == "" {
		t.Fatal("工具状态错误", i)
	}
	if p.Input == nil || !strings.Contains(*p.Input, []string{"first.txt", "second.txt"}[i]) {
		t.Fatal("工具输入错误", i)
	}
	if p.Output == nil || *p.Output != []string{"第一份结果", "第二份结果"}[i] {
		t.Fatal("工具结果错误", i)
	}
}

func checkToolHistory(t *testing.T, history []wire.Message) {
	t.Helper()
	if len(history) < 4 || history[2].Text != "并行读取" {
		t.Fatal("原生历史缺少第二轮提问")
	}
	parts := history[3].Parts
	if len(parts) < 4 || parts[0].Text != "读取文件" || parts[1].Text != "公开思考" {
		t.Fatal("原生历史缺少正文或公开思考")
	}
	checkTool(t, parts[2], 0)
	checkTool(t, parts[3], 1)
}

func checkModelReconnect(t *testing.T, s *agentStack, in wire.TaskInput) {
	t.Helper()
	s.run(t, "stop")
	for _, api := range []*agentHTTP{s.a, s.b} {
		for _, path := range []string{"/task?id=", "/task/stream?id="} {
			agentRejected(t, api.web(t, path+in.TaskID, nil), http.StatusOK, 10009)
		}
		agentRejected(t, api.web(t, "/task", agentJSON(t, in)), http.StatusOK, 10009)
	}
	s.run(t, "start")
	waitChoice(t, s, in, in.SessionID)
	s.submit(t, in, false)
	history := wire.TaskInput{
		Action: "history", TaskID: uuid.NewString(), MachineID: in.MachineID,
		Harness: in.Harness, WorkspaceID: in.WorkspaceID, SessionID: in.SessionID,
	}
	events := modelEvents(t, s, history)
	if len(events) != 2 || events[1].Type != "done" {
		t.Fatal("重连未读到原生历史")
	}
	checkToolHistory(t, events[0].Messages)
	checkModelCalls(t, in.Harness, s.prompts(t))
}

func checkModelCalls(t *testing.T, harness string, calls []nativePrompt) {
	t.Helper()
	if len(calls) != 3 || calls[0].ID == "" || calls[0].ID == "s01" {
		t.Fatal("新建身份错误、重复执行或未执行", harness, len(calls))
	}
	for i, text := range []string{"选模首问", "并行读取", "沿用偏好"} {
		want := nativePrompt{Harness: harness, ID: calls[0].ID, Text: text, Effort: []string{"low", "high", "high"}[i]}
		if harness == "codex" {
			want.Model = []string{"native-a", "native-b", "native-b"}[i]
		} else {
			want.Provider, want.Model = []string{"stub", "other", "other"}[i], "local"
		}
		if calls[i] != want {
			t.Fatal("实际调用的原生会话、模型、提供方、档位或提问不符", harness, i)
		}
	}
}

func assertPublic(t *testing.T, raw []byte) {
	t.Helper()
	for _, marker := range []string{"PRIVATE", "FORBIDDEN", "native-a", "native-b", "native-c", "私有", "不可见摘要", "放弃的分支"} {
		if bytes.Contains(raw, []byte(marker)) {
			t.Fatal("输出包含原生内部字段")
		}
	}
}
