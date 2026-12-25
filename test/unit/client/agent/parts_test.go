package agent_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

func TestAgentSafeDetail(t *testing.T) {
	t.Parallel()
	secret := "PRIVATE_CANARY"
	for i, raw := range []string{
		`{"visible":"ok","args":[{"api_key":"PRIVATE_CANARY"},{"password":{"inner":"PRIVATE_CANARY"}}]}`,
		`{"au\u0074horization":"Bearer PRIVATE_CANARY","text":"--token PRIVATE_CANARY"}`,
		`{"outer":"{\"privateKey\":\"PRIVATE_CANARY\"}"}`,
		`curl -H 'Authorization: Basic PRIVATE_CANARY' https://local.invalid`,
		`https://local.invalid?q=ok&access_token=PRIVATE_CANARY`,
		`https://user:PRIVATE_CANARY@local.invalid`,
		`https://local.invalid?api%5Fkey=PRIVATE_CANARY`,
		`--password='PRIVATE_CANARY not-closed`,
		`{"data":"token=PRIVATE_CANARY","data":"ok"}`,
		`{"args":["--token","PRIVATE_CANARY"],"ok":true}`,
		`["curl","-u","user:PRIVATE_CANARY"]`, `["Bearer","PRIVATE_CANARY"]`,
		`https://local.invalid?auth=PRIVATE_CANARY`, `TOKEN PRIVATE_CANARY`,
		`cmd --args "{\"api_key\":\"PRIVATE_CANARY\"}"`,
		"access_to\tken=PRIVATE_CANARY", "\x1b]0;PRIVATE_CANARY\x07",
		`Authorization: Bearer PRIVATE_CANARY`, `curl -u alice:PRIVATE_CANARY`,
		`--client-secret PRIVATE_CANARY`, `my_api_key: PRIVATE_CANARY`,
		`{"data":{"passphrase" : { "text":"PRIVATE_CANARY" }}}`,
		`export OPENAI_API_KEY=PRIVATE_CANARY`,
		"-----BEGIN OPENSSH PRIVATE KEY-----\nPRIVATE_CANARY\n-----END OPENSSH PRIVATE KEY-----",
		"BEAR\x00ER PRIVATE_CANARY", "to\x1b[31mken=PRIVATE_CANARY", "pass\u200bword: PRIVATE_CANARY",
		"sk-proj-PRIVATE_CANARY", "ghp_PRIVATE_CANARY", "Cookie: id=PRIVATE_CANARY",
	} {
		text, redacted, _ := native.SafeDetail(raw)
		if !redacted || strings.Contains(text, secret) || text == "" || !utf8.ValidString(text) || len(text) > 16384 {
			t.Errorf("第 %d 项凭据未安全处理", i)
		}
		if i == 0 && !strings.Contains(text, "ok") {
			t.Error("不应丢失安全的 JSON 相邻字段")
		}
	}
	for _, plain := range []string{"[INFO] received", "git status\nclean", "", "{\"param\": \"ok\"}"} {
		if text, redacted, cut := native.SafeDetail(plain); text != plain || redacted || cut {
			t.Fatal("安全详情应原样保留")
		}
	}
	text, _, _ := native.SafeDetail("a\x01b\u202ec\x7f")
	if strings.ContainsAny(text, "\x01\u202e\x7f") {
		t.Fatal("显示值仍有控制字符")
	}
	long := strings.Repeat("界", 5500) + " --api-key " + secret
	if text, redacted, cut := native.SafeDetail(long); !redacted || !cut || len(text) > 16384 || !utf8.ValidString(text) {
		t.Fatal("必须先清洗完整内容，再按字节截断")
	}
	if text, redacted, cut := native.SafeDetail(strings.Repeat("界", 5461) + "x"); redacted || cut || len(text) != 16384 {
		t.Fatal("恰好达到字节上限的安全内容不应缩短")
	}
}

func TestAgentMixedCredentials(t *testing.T) {
	t.Parallel()
	for i, tc := range []struct{ raw, keep string }{
		{raw: `{"password":"x","args":["Bearer","PRIVATE_CANARY"]}`},
		{raw: `{"password":"[REDACTED]","args":["Basic","PRIVATE_CANARY"],"visible":"keep"}`, keep: "keep"},
		{raw: `{"visible":"keep","data":{"token":"x","args":["Be\u0061rer","PRIVATE_CANARY"]}}`, keep: "keep"},
		{raw: `{"visible":"keep","password":"x","args":["normal","value"]}`, keep: "normal"},
		{raw: `{"password":"x","nested":{"data":"token=PRIVATE_CANARY","data":"ok"}}`},
	} {
		raw := tc.raw
		for range 2 {
			text, hidden, cut := native.SafeDetail(raw)
			if !hidden || cut || strings.Contains(text, "PRIVATE_CANARY") || !strings.Contains(text, "[REDACTED]") {
				t.Errorf("第 %d 项混合凭据未安全处理", i)
				break
			}
			if !strings.Contains(text, tc.keep) {
				t.Errorf("第 %d 项的安全字段不应丢失", i)
				break
			}
			raw = text
		}
	}
}

func TestAgentAttachedCredentials(t *testing.T) {
	t.Parallel()
	for i, raw := range []string{
		`curl -ualice:PRIVATE_CANARY https://local.invalid`,
		`curl -u'alice:PRIVATE_CANARY' https://local.invalid`,
		`curl "-ualice:PRIVATE_CANARY" https://local.invalid`,
		`{"args":["curl","-ualice:PRIVATE_CANARY"],"visible":"ok"}`,
		`curl "-uAlice Smith:PRIVATE_CANARY"`,
		`curl '-uAlice Smith:PRIVATE_CANARY with spaces'`,
		`curl -uAlice\ Smith:foo\ bar\:PRIVATE_CANARY`,
		`curl "-uAlice \"A\" Smith:foo\\bar\"PRIVATE_CANARY"`,
		`["curl","-uAlice Smith:PRIVATE_CANARY"]`,
		`{"args":["curl","-uAlice Smith:PRIVATE_CANARY"],"args":["ok"]}`,
		`{"args":["curl","-uAlice \"A\" Smith:p\\ass\"PRIVATE_CANARY"],"visible":"ok"}`,
		`{"args":["curl","-uAlice\u0020Smith\u003afoo bar PRIVATE_CANARY"],"visible":"ok"}`,
	} {
		text, hidden, _ := native.SafeDetail(raw)
		if !hidden || strings.Contains(text, "PRIVATE_CANARY") || !strings.Contains(text, "[REDACTED]") {
			t.Errorf("第 %d 项紧连 -u 的口令泄露", i)
		}
		if strings.Contains(raw, `"visible"`) && !strings.Contains(text, `"ok"`) {
			t.Errorf("第 %d 项不应丢失安全相邻字段", i)
		}
	}
	for _, plain := range []string{
		`git status -uno`, `git status -uno --short`, `{"args":["git","status","-uno"],"visible":"ok"}`,
	} {
		if text, hidden, _ := native.SafeDetail(plain); hidden || text != plain {
			t.Fatal("非认证参数不应被误删")
		}
	}
}

func TestAgentDetailReplay(t *testing.T) {
	t.Parallel()
	input := `{"command":"` + strings.Repeat("界", 6000) + `"}`
	p := wire.Part{ID: "part", CallID: "call", Type: "tool", Name: "run", Phase: "started", Input: &input}
	projected, err := native.SafePart(p)
	if err != nil || !projected.Truncated || projected.Input == nil || !strings.Contains(*projected.Input, "command") {
		t.Fatal("完整可见 JSON 应按 UTF-8 限长")
	}
	again, err := native.SafePart(projected)
	if err != nil || again.Redacted || again.Input == nil || *again.Input != *projected.Input {
		t.Fatal("队列二次投影误将截断后的安全 JSON 当成不完整凭据")
	}
	if native.SafeModelName("Basic") != "Basic" {
		t.Fatal("独立的模型名不是认证头")
	}
}

func TestAgentToolIdentifier(t *testing.T) {
	t.Parallel()
	p := wire.Part{ID: "part", CallID: "call", Type: "tool", Name: strings.Repeat("n", 128), Phase: "finished"}
	if _, err := native.SafePart(p); err != nil {
		t.Error("合法的最长工具名不应按模型标题截断")
	}
	p.Name = "shell"
	for _, field := range []*string{&p.ID, &p.CallID, &p.Name} {
		prior := *field
		*field = "sk-PRIVATE_CANARY"
		if _, err := native.SafePart(p); err == nil {
			t.Error("不可通过标识字段传递令牌")
		}
		*field = prior
	}
}

func TestAgentVisiblePart(t *testing.T) {
	t.Parallel()
	id := native.VisibleID("session", "turn", "item")
	if !wire.ValidID(id) || id == native.VisibleID("session", "next-turn", "item") ||
		id != native.VisibleID("session", "turn", "item") {
		t.Fatal("块 ID 必须稳定且隔离原生轮次")
	}
	var events []wire.Event
	emit := func(e wire.Event) error { events = append(events, e); return nil }
	p := wire.Part{ID: id, Type: "reasoning", Summary: true, Text: "Authorization: Bea"}
	if err := native.EmitPart("m", "append", p, emit); err == nil || len(events) != 0 {
		t.Fatal("未闭合的思考增量不得出机")
	}
	p.Text += "rer PRIVATE_CANARY"
	if err := native.EmitPart("m", "put", p, emit); err != nil || len(events) != 1 || !events[0].Part.Summary ||
		strings.Contains(events[0].Part.Text, "PRIVATE_CANARY") || events[0].Part.Redacted {
		t.Fatal("跨片凭据必须在完整投影后一次性发送", err)
	}
	events = nil
	p = wire.Part{ID: id, Type: "text", Text: strings.Repeat("界🍒", 20000)}
	if err := native.EmitPart("m", "put", p, emit); err != nil || len(events) < 2 {
		t.Fatal("长正文没有拆分", err)
	}
	checkCLIEvents(t, events)
	var joined strings.Builder
	for i, event := range events {
		if event.Type != "part" || event.Part.ID != id || (event.Op == "put") != (i == 0) || !utf8.ValidString(event.Part.Text) {
			t.Fatal("同一块应先覆盖后追加，不能拆开 UTF-8 字符")
		}
		joined.WriteString(event.Part.Text)
	}
	if joined.String() != p.Text {
		t.Fatal("正文拆分有重复或丢失")
	}
}

func checkCLIEvents(t *testing.T, events []wire.Event) {
	t.Helper()
	actor := port.Actor{UserID: 1, APIKeyID: 2, MachineID: strings.Repeat("d", 64)}
	in := wire.EventInput{BootID: transportBoot, TaskID: transportTask, Events: events}
	for i := range in.Events {
		in.Events[i].Seq = int64(i + 1)
	}
	raw, err := sonic.Marshal(in)
	var decoded wire.EventInput
	if err != nil || sonic.Unmarshal(raw, &decoded) != nil || command.ValidateEvent(actor, decoded) != nil {
		t.Fatal("CLI 安全投影不能通过 API 协议校验")
	}
}

func TestAgentManyToolsHistory(t *testing.T) {
	t.Parallel()
	m := wire.Message{MessageID: "id", Role: "assistant", CreatedAt: time.Unix(1, 0)}
	for i := range 2500 {
		id := strconv.Itoa(i)
		m.Parts = append(m.Parts, wire.Part{ID: id, CallID: id, Name: "read", Type: "tool", Phase: "failed"})
	}
	page, err := native.History(wire.TaskInput{}, "branch", []wire.Message{m})
	if err != nil || page.Before != nil || len(page.Messages) != 1 || len(page.Messages[0].Parts) == 0 {
		t.Fatal("极端工具数量不应导致无进展")
	}
	parts := page.Messages[0].Parts
	if !strings.Contains(parts[len(parts)-1].Text, "截断") || parts[0].Type != "tool" {
		t.Fatal("工具元数据超限需保留前缀并说明截断")
	}
	checkCLIEvents(t, []wire.Event{page})
}

func TestAgentPartHistory(t *testing.T) {
	t.Parallel()
	in := wire.TaskInput{MachineID: "machine", Harness: "codex", WorkspaceID: "workspace", SessionID: "session"}
	at := time.Unix(1, 0).UTC()
	input, result := `{"nested":{"api_key":"PRIVATE_CANARY"}}`, strings.Repeat("界\n", 9000)
	tool := wire.Part{ID: "a", Type: "tool", CallID: "one", Name: "shell", Phase: "finished", Input: &input, Output: &result}
	parts := []wire.Part{{ID: "answer", Type: "text", Text: strings.Repeat("正文\n", 14000)}}
	for i := range 9 {
		p := tool
		p.ID, p.CallID = strconv.Itoa(i), strconv.Itoa(i)
		parts = append(parts, p)
	}
	msgs := []wire.Message{
		{MessageID: "old", Role: "assistant", CreatedAt: at, Parts: []wire.Part{tool}},
		{MessageID: "new", Role: "assistant", CreatedAt: at, Parts: parts},
	}
	page, err := native.History(in, "branch", msgs)
	if err != nil || len(page.Messages) != 1 || page.Before == nil {
		t.Fatal("首条详情超限也必须返回可翻页的安全消息", err)
	}
	data, err := sonic.Marshal(page)
	got := page.Messages[0].Parts
	if err != nil || len(data) > 128<<10 || strings.Contains(string(data), "PRIVATE_CANARY") ||
		len(got) != len(parts) || got[0].Text != parts[0].Text || !got[1].Truncated {
		t.Fatal("优先缩短详情而非正文，且不改变块顺序")
	}
	in.Before = *page.Before
	older, err := native.History(in, "branch", msgs)
	if err != nil || older.Before != nil || len(older.Messages) != 1 || len(older.Messages[0].Parts) != 1 {
		t.Fatal("仅包含工具的前页丢失或游标无进展", err)
	}
	p := older.Messages[0].Parts[0]
	if !p.Redacted || !p.Truncated || p.Input == nil || strings.Contains(*p.Input, "PRIVATE_CANARY") ||
		p.Output == nil || len(*p.Output) > 16384 || !utf8.ValidString(*p.Output) || *tool.Input != input {
		t.Fatal("工具详情未单独清洗、限长，或原始消息被修改")
	}
	in.Before = ""
	msgs[1].Parts = []wire.Part{{ID: "body", Type: "text", Text: strings.Repeat("🤝\x01", 80000)}}
	huge, err := native.History(in, "branch", msgs)
	if err != nil || huge.Before == nil || *huge.Before != *page.Before || len(huge.Messages) != 1 ||
		huge.Messages[0].MessageID != page.Messages[0].MessageID || len(huge.Messages[0].Parts) != 1 {
		t.Fatal("超长正文导致身份或游标变化", err)
	}
	data, err = sonic.Marshal(huge)
	text := huge.Messages[0].Parts[0].Text
	if err != nil || len(data) > 128<<10 || !utf8.ValidString(text) || !strings.Contains(text, "截断") {
		t.Fatal("正文未按转义后的 UTF-8 长度截断")
	}
	for _, e := range []wire.Event{page, older, huge} {
		checkCLIEvents(t, []wire.Event{e})
	}
	msgs[1].Parts = []wire.Part{tool, tool}
	if _, err := native.History(in, "branch", msgs); !errors.Is(err, native.ErrNative) {
		t.Fatal("重复块 ID 不可发送")
	}
}
