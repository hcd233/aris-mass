package agentconnection_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/redis/go-redis/v9"
	"github.com/samber/lo"
)

type agentStack struct {
	*agentMachine
	agentFaults
	client            *redis.Client
	a, b              *agentHTTP
	harness, cli, url string
}

type agentMachine struct {
	cli, home, work, name, device string
	env                           []string
	web                           *agentHTTP
	task                          wire.TaskInput
}

type nativePrompt struct {
	Harness  string
	ID       string
	Text     string
	Model    string
	Provider string
	Effort   string
}

func startAgentStack(t *testing.T, harness string) *agentStack {
	t.Helper()
	return newAgentStack(t, harness, agentRedis(t), buildAgentCLI(t))
}

func buildAgentCLI(t *testing.T) string {
	t.Helper()
	cli := filepath.Join(t.TempDir(), "aris")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, "./cmd/client") //nolint:gosec // 输出到测试自己的临时目录。
	build.Dir = "../../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return cli
}

func newAgentStack(t *testing.T, harness string, client *redis.Client, cli string) *agentStack {
	t.Helper()
	s := &agentStack{client: client, harness: harness, cli: cli, a: newAgentHTTP(t, client), b: newAgentHTTP(t, client)}
	s.a.http.Timeout, s.b.http.Timeout = 25*time.Second, 25*time.Second
	proxy := httptest.NewServer(s.handler(t))
	t.Cleanup(proxy.Close)
	s.url = proxy.URL
	s.agentMachine = s.machine(t, agentOwnerKey, s.a.jwt)
	return s
}

func (s *agentStack) machine(t *testing.T, key, jwt string) *agentMachine {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &agentMachine{home: home, work: filepath.Join(home, "project"), cli: s.cli}
	auth := *s.a
	auth.jwt = jwt
	m.web = &auth
	m.tools(t, s.url)
	paths := config.Paths{Root: filepath.Join(home, ".aris")}
	if err := config.NewStore(paths).Save(t.Context(), config.Config{Host: s.url, APIKey: key}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("fixtures/requests/resume.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := sonic.Unmarshal(raw, &m.task); err != nil {
		t.Fatal(err)
	}
	m.task.Harness = s.harness
	m.run(t, "start")
	t.Cleanup(func() { m.run(t, "stop") })
	token, err := agent.LoadDevice(paths.Root)
	if err != nil {
		t.Fatal(err)
	}
	m.device = base64.RawURLEncoding.EncodeToString(token[:])
	digest := sha256.Sum256(token[:])
	m.task.MachineID = hex.EncodeToString(digest[:])
	m.ready(t)
	return m
}

func (m *agentMachine) tools(t *testing.T, origin string) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil || !filepath.IsAbs(python) {
		t.Fatal("受控原生进程需要 Python 3", err)
	}
	script, err := filepath.Abs("fixtures/native.py")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(m.home, "bin")
	for _, dir := range []string{bin, m.work} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m.env = []string{
		"HOME=" + m.home, "PATH=" + bin, "ARIS_NO_UPDATE_CHECK=1", "TERM=dumb",
		"CODEX_HOME=" + filepath.Join(m.home, ".codex"), "PI_CODING_AGENT_DIR=" + filepath.Join(m.home, ".pi"),
		"TEST_PYTHON=" + python, "TEST_NATIVE=" + script, "TEST_PORT=" + strings.TrimPrefix(origin, "http://127.0.0.1:"),
	}
	seed := exec.CommandContext(t.Context(), python, "-ISB", script, "seed") //nolint:gosec // 只运行仓库里的受控测试协议。
	seed.Dir, seed.Env = m.work, m.env
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for _, h := range []string{"codex", "pi"} {
		body := "#!/bin/sh\nexec \"$TEST_PYTHON\" -ISB \"$TEST_NATIVE\" " + h + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, h), []byte(body), 0o700); err != nil { //nolint:gosec // 临时私有目录中的可执行夹具。
			t.Fatal(err)
		}
	}
}

func (m *agentMachine) run(t *testing.T, action string) string {
	t.Helper()
	// 清理阶段 t.Context 已取消，仍需通过 stop 收回持锁的守护进程。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.cli, "agent", action) //nolint:gosec // 临时目录内刚构建的 aris，动作来自测试。
	cmd.Dir, cmd.Env = m.work, m.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("aris agent %s 失败 %v %s", action, err, out)
	}
	return string(out)
}

func (m *agentMachine) ready(t *testing.T) {
	t.Helper()
	deadline := time.After(25 * time.Second)
	tick := time.Tick(100 * time.Millisecond)
	for {
		found := agentSuccess[wire.MachineList](t, m.web.web(t, "/machine/list", nil))
		for _, machine := range found.Machines {
			if machine.MachineID != m.task.MachineID || !machine.Online {
				continue
			}
			m.name = machine.Name
			ready := lo.CountBy(machine.Harnesses, func(h wire.Harness) bool { return h.Status == "ready" })
			selected, _ := lo.Find(machine.Harnesses, func(h wire.Harness) bool { return h.Harness == m.task.Harness })
			if ready != 2 || selected.SessionCount == 0 {
				continue
			}
			path := "/catalog?part=0&machineId=" + machine.MachineID + "&harness=" + selected.Harness + "&catalogId=" + selected.CatalogID
			page := agentSuccess[wire.CatalogPage](t, m.web.web(t, path, nil))
			if len(page.Sessions) != 1 {
				t.Fatal("预期一个原生会话", page.Sessions)
			}
			m.task.WorkspaceID, m.task.SessionID = page.Sessions[0].WorkspaceID, page.Sessions[0].SessionID
			return
		}
		select {
		case <-deadline:
			t.Fatal("两套受控工具未完成同步", m.run(t, "status"))
		case <-tick:
		}
	}
}

func (m *agentMachine) boot(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.home, ".aris", "agent", "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state agent.Status
	if err := sonic.Unmarshal(raw, &state); err != nil || state.BootID == "" {
		t.Fatal("启动批次不可用", err)
	}
	return state.BootID
}

func (m *agentMachine) prompts(t *testing.T) []nativePrompt {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.home, "prompts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	calls := []nativePrompt{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var p nativePrompt
		if err := sonic.UnmarshalString(line, &p); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, p)
	}
	return calls
}
