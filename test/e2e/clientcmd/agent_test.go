package clientcmd_e2e

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

const (
	daemonTestKey  = "test-only-aris-key"
	daemonTestTask = "31b7636a-69f1-481e-a303-31585231a63b"
)

type agentCLI struct {
	binary, home, dir string
	server            *httptest.Server
	registered        atomic.Int32
	polls             atomic.Int32
	offline           atomic.Int32
	reject            atomic.Bool
	disconnect        atomic.Bool
	failPiReport      atomic.Bool
	offerTask         atomic.Bool
	blockPoll         atomic.Bool
	upgraded          atomic.Bool
	holdEvents        atomic.Bool
	drainHeartbeat    atomic.Bool
	registerGate      chan struct{}
	eventGate         chan struct{}
}

type localStatus struct {
	PID            int       `json:"pid"`
	Version        string    `json:"version"`
	Active         int       `json:"active"`
	RestartPending bool      `json:"restartPending"`
	BootID         string    `json:"bootId"`
	CWD            string    `json:"cwd"`
	Connected      bool      `json:"connected"`
	LogFailed      bool      `json:"logFailed"`
	SyncFailed     bool      `json:"syncFailed"`
	LastIssue      string    `json:"lastIssue"`
	Heartbeat      time.Time `json:"lastHeartbeat"`
	Sync           time.Time `json:"lastSync"`
	Pi             struct {
		Skipped int `json:"skipped"`
	} `json:"pi"`
}

const (
	registrationTrace = "11111111-1111-4111-8111-111111111111"
	pollTrace         = "22222222-2222-4222-9222-222222222222"
	syncTrace         = "33333333-3333-4333-a333-333333333333"
)

func TestAgentDaemon(t *testing.T) {
	t.Parallel()
	binary := buildClient(t, projectRoot(t), "-X main.version=v1.2.3")
	for name, check := range map[string]func(*testing.T, *agentCLI){
		"单个工具同步异常后恢复":     agentSyncFailure,
		"日志无法写入仍可同步并报告故障": agentLogUnavailable,
		"旧日志轮转后权限不变":      agentLogRotate,
		"设备文件损坏及时退出":      agentInvalidDevice,
		"不合法地址不显示凭据":      agentInvalidURL,
		"父进程退出打断设备锁等待":    agentParentBlocked,
		"停止打断设备锁等待":       agentStopBlocked,
		"设备锁释放前已请求停止":     agentStopBeforeRegister,
		"停止打断注册":          agentStopRegister,
		"停止打断父进程确认等待":     agentStopConfirm,
		"锁文件被替换后下线":       agentLockReplaced,
		"锁内批次被改写后下线":      agentLockOverwritten,
		"启动过程中配置切换":       agentConfigRace,
		"损坏的陈旧锁可以重建":      agentStaleLock,
		"停止长轮询时回收扫描进程":    agentCancelScan,
		"显式启动和原有状态":       agentInit,
		"终端退出后重连与重复启停":    agentLifecycle,
		"注册失败与脱敏":         agentDenied,
		"启动超时回收子进程":       agentTimeout,
		"父进程退出不接单":        agentParentExit,
		"并发启动只注册一次":       agentConcurrentStart,
		"停止标志只针对当前批次":     agentStale,
		"配置切换不转发到新地址":     agentConfigChange,
		"拒绝不安全的锁文件":       agentLockSymlink,
		"注册期间启动目录被替换":     agentStartDirRace,
		"旧账号持锁不能确认新启动":    agentOldConfig,
		"停止标志阻止重复启动":      agentStopping,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			check(t, newAgentCLI(t, binary))
		})
	}
}

func newAgentCLI(t *testing.T, binary string) *agentCLI {
	t.Helper()
	return newAgentWithTransport(t, binary, nil)
}

func newAgentWithTransport(t *testing.T, binary string, wrap func(http.Handler) http.Handler) *agentCLI {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &agentCLI{binary: binary, home: home, dir: filepath.Join(home, ".aris", "agent"), registerGate: make(chan struct{}, 1)}
	for _, dir := range []string{"bin", "work"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("fixtures/requests/register.json")
	if err != nil {
		t.Fatal(err)
	}
	var want wire.RegisterInput
	if err := sonic.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	want.Name, err = os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	want.OS, want.Arch = runtime.GOOS, runtime.GOARCH
	c.eventGate = make(chan struct{})
	handler := c.handler(t, want)
	if wrap != nil {
		handler = wrap(handler)
	}
	c.server = httptest.NewServer(handler)
	t.Cleanup(c.server.Close)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 12*time.Second)
		defer cancel()
		_ = c.command(ctx, "agent", "stop").Run()
	})
	c.save(t, c.server.URL, daemonTestKey)
	return c
}

func (c *agentCLI) handler(t *testing.T, want wire.RegisterInput) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || r.URL.Path == "/api/cli/v1/aris/client/check" {
			return
		}
		body := checkAgentRequest(t, r)
		if body == nil {
			return
		}
		revisions := map[string]int64{"codex": 0, "pi": 0}
		var reply any
		switch r.URL.Path {
		case "/api/cli/v1/agent/register":
			c.registered.Add(1)
			c.checkRegistration(t, body, want)
			if c.reject.Load() {
				w.Header().Set("X-Trace-Id", registrationTrace)
				http.Error(w, "private-error", http.StatusUnauthorized)
				return
			}
			if !c.awaitRegistration(t, r) {
				return
			}
			reply = wire.RegisterResult{MachineID: strings.Repeat("a", 64), ServerTime: time.Now(),
				HeartbeatSeconds: 15, OfflineSeconds: 60, CatalogRevisions: revisions}
		case "/api/cli/v1/agent/poll":
			out := c.pollResult(t, w, r, body)
			if out == nil {
				return
			}
			out.CatalogRevisions = revisions
			reply = out
		case "/api/cli/v1/agent/event":
			checkTaskEvent(t, body)
			c.waitForAck(r.Context())
			reply = wire.EventResult{AckSeq: 1, State: "failed"}
		case "/api/cli/v1/agent/report":
			var in wire.ReportInput
			if err := sonic.Unmarshal(body, &in); err != nil {
				t.Error(err)
			}
			if in.Harness == "pi" && c.failPiReport.Load() {
				w.Header().Set("X-Trace-Id", syncTrace)
				http.Error(w, "private-sync-error", http.StatusServiceUnavailable)
				return
			}
			reply = wire.ReportResult{Generation: in.Generation, NextPart: in.Part + 1, Committed: in.Part+1 == in.Parts}
		case "/api/cli/v1/agent/offline":
			c.offline.Add(1)
			reply = wire.OfflineResult{Offline: true}
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		data, err := sonic.Marshal(reply)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(data)
	})
}

func (c *agentCLI) pollResult(t *testing.T, w http.ResponseWriter, r *http.Request, body []byte) *wire.PollResult {
	t.Helper()
	c.polls.Add(1)
	if c.disconnect.Load() {
		w.Header().Set("X-Trace-Id", pollTrace)
		http.Error(w, "private-error", http.StatusServiceUnavailable)
		return nil
	}
	if c.blockPoll.Load() {
		<-r.Context().Done()
		return nil
	}
	var in wire.PollInput
	if err := sonic.Unmarshal(body, &in); err != nil {
		t.Error(err)
	}
	out := wire.PollResult{ServerTime: time.Now(), Leases: []wire.Lease{}}
	if in.Capacity == 0 && slices.Contains(in.ActiveTaskIDs, daemonTestTask) {
		c.drainHeartbeat.Store(true)
	}
	if c.offerTask.Swap(false) {
		out.Task = &wire.TaskInput{TaskID: daemonTestTask, MachineID: strings.Repeat("a", 64), Harness: "codex",
			Action: "send", WorkspaceID: strings.Repeat("b", 64), SessionID: strings.Repeat("c", 64), Text: "private-prompt"}
	}
	if out.Task != nil || slices.Contains(in.ActiveTaskIDs, daemonTestTask) {
		out.Leases = append(out.Leases, wire.Lease{TaskID: daemonTestTask, RemainingMs: 60000})
	}
	return &out
}

func (c *agentCLI) waitForAck(ctx context.Context) {
	if !c.holdEvents.Load() {
		return
	}
	select {
	case <-ctx.Done():
	case <-c.eventGate:
	}
}

func (c *agentCLI) releaseAck() {
	if c.holdEvents.Swap(false) {
		close(c.eventGate)
	}
}

func checkTaskEvent(t *testing.T, body []byte) {
	t.Helper()
	var in wire.EventInput
	if err := sonic.Unmarshal(body, &in); err != nil || in.TaskID != daemonTestTask ||
		len(in.Events) != 1 || in.Events[0].Reason != "unsupported" {
		t.Error("missing tool should produce one unsupported result")
	}
}

func checkAgentRequest(t *testing.T, r *http.Request) []byte {
	t.Helper()
	if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+daemonTestKey || r.Header.Get("X-Aris-Device") == "" {
		t.Errorf("unexpected identity at %s", r.URL.Path)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil
	}
	if strings.Contains(string(body), "private-") {
		t.Error("sensitive metadata sent")
	}
	return body
}

func (c *agentCLI) checkRegistration(t *testing.T, body []byte, want wire.RegisterInput) {
	t.Helper()
	if c.upgraded.Load() {
		want.Version = "v1.2.4"
	}
	var in wire.RegisterInput
	if err := sonic.Unmarshal(body, &in); err != nil || !wire.ValidTaskID(in.BootID) {
		t.Error("invalid boot")
	}
	want.BootID = in.BootID
	if in != want {
		t.Error("unexpected registration fields")
	}
}

func (c *agentCLI) awaitRegistration(t *testing.T, r *http.Request) bool {
	t.Helper()
	select {
	case <-r.Context().Done():
		return false
	case <-c.registerGate:
		return true
	case <-t.Context().Done():
		return false
	}
}

func (c *agentCLI) save(t *testing.T, host, key string) {
	t.Helper()
	store := config.NewStore(config.Paths{Root: filepath.Join(c.home, ".aris")})
	if err := store.Save(t.Context(), config.Config{Host: host, APIKey: key}); err != nil {
		t.Fatal(err)
	}
}

func (c *agentCLI) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, args...)
	cmd.Dir = filepath.Join(c.home, "work")
	cmd.Env = []string{
		"HOME=" + c.home, "PATH=.:" + filepath.Join(c.home, "bin"), "ARIS_NO_UPDATE_CHECK=1", "ARIS_LANG=zh",
	}
	cmd.WaitDelay = time.Second
	return cmd
}

func (c *agentCLI) run(t *testing.T, action string, success bool) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	out, err := c.command(ctx, "agent", action).CombinedOutput()
	if (err == nil) != success || ctx.Err() != nil {
		t.Fatalf("agent %s: %v %s", action, err, out)
	}
	return string(out)
}

func (c *agentCLI) start(t *testing.T) string {
	t.Helper()
	c.registerGate <- struct{}{}
	return c.run(t, "start", true)
}

func (c *agentCLI) read() localStatus {
	raw, err := os.ReadFile(filepath.Join(c.dir, "status.json"))
	var status localStatus
	if err == nil && sonic.Unmarshal(raw, &status) == nil {
		return status
	}
	return localStatus{}
}

func waitAgent(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.After(6 * time.Second)
	tick := time.Tick(25 * time.Millisecond)
	for !check() {
		select {
		case <-deadline:
			t.Fatal("daemon did not reach expected state")
		case <-tick:
		}
	}
}

func assertAgentText(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, value := range want {
		if !strings.Contains(out, value) {
			t.Fatalf("missing %q in %q", value, out)
		}
	}
	if strings.Contains(out, daemonTestKey) || strings.Contains(out, "private-") {
		t.Fatal("sensitive output")
	}
}

// 停机后通过只读接口检查事件，另查原始文件，防止只在读取时过滤了敏感数据。
func (c *agentCLI) events(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(c.dir, "agent.log"))
	if err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, string(raw))
	device, _ := os.ReadFile(filepath.Join(c.dir, "device"))
	for _, bait := range []string{
		c.home, c.server.URL, c.read().BootID, base64.RawURLEncoding.EncodeToString(device),
		daemonTestTask, strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64),
	} {
		if bait != "" && strings.Contains(string(raw), bait) {
			t.Fatal("sensitive agent log")
		}
	}
	got := []string{}
	err = agent.ReadLogs(
		t.Context(),
		filepath.Dir(c.dir),
		agent.LogOptions{Tail: 100},
		func(e agent.LogEntry) error {
			code := e.Event
			if e.Tool != "" {
				code += ":" + e.Tool
			}
			if e.Reason != "" {
				code += ":" + e.Reason
			}
			got = append(got, code)
			return nil
		},
		func() { t.Error("invalid daemon log") },
	)
	if err != nil || len(got) < 2 || got[0] != "started" || got[len(got)-1] != "stopped" {
		t.Fatalf("daemon log: %v %v", got, err)
	}
	return got
}

func agentSyncFailure(t *testing.T, c *agentCLI) {
	t.Helper()
	c.failPiReport.Store(true)
	c.start(t)
	waitAgent(t, func() bool {
		state := c.read()
		return state.Connected && state.SyncFailed && !state.Sync.IsZero() && !state.LogFailed
	})
	assertAgentText(t, c.run(t, "status", true), "已连接", "同步异常", "aris agent logs")
	c.failPiReport.Store(false)
	waitAgent(t, func() bool {
		state := c.read()
		return !state.SyncFailed && state.Connected
	})
	c.run(t, "stop", true)
	got := c.events(t)
	assertAgentText(t, c.run(t, "logs", true), syncTrace)
	failed, recovered := slices.Index(got, "sync_failed:pi:network"), slices.Index(got, "sync_recovered:pi")
	if failed < 0 || recovered <= failed || len(got) != 7 {
		t.Fatalf("single-tool sync failure: %v", got)
	}
}

func agentLogUnavailable(t *testing.T, c *agentCLI) {
	t.Helper()
	path := filepath.Join(c.dir, "agent.log")
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	c.offerTask.Store(true)
	assertAgentText(t, c.start(t), "已连接")
	waitAgent(t, func() bool {
		state := c.read()
		return state.LogFailed && state.Connected && !state.Sync.IsZero() &&
			c.polls.Load() > 1 && state.LastIssue == "unsupported"
	})
	assertAgentText(t, c.run(t, "status", true), "已连接", "日志写入失败", "任务异常", "不支持", "aris agent logs")
	c.run(t, "stop", true)
	if info, err := os.Stat(path); err != nil || !info.IsDir() || c.offline.Load() != 1 {
		t.Fatal("log error interfered with the agent or replaced a directory")
	}
}

func agentLogRotate(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const limit = 5 << 20
	path := filepath.Join(c.dir, "agent.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("\n", limit)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	c.run(t, "stop", true)
	for _, name := range []string{path, path + ".1"} {
		info, err := os.Lstat(name)
		if err != nil || info.Mode() != 0o600 || (info.Size() == limit) != (name != path) {
			t.Fatalf("rotation or mode: %v %v", info, err)
		}
	}
}

func agentInit(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Remove(filepath.Join(c.home, ".aris", "config.json")); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.run(t, "start", false), "aris init")
	c.terminal(t, true)
	out, err := c.command(t.Context(), "status", "--json").Output()
	var current map[string]any
	if err != nil || sonic.Unmarshal(out, &current) != nil {
		t.Fatalf("status --json: %v %s", err, out)
	}
	if current["host"] != c.server.URL || current["authOk"] != true || current["serverOk"] != true || current["agent"] != nil {
		t.Fatalf("ordinary status changed: %s", out)
	}
	if _, err := os.Stat(c.dir); !errors.Is(err, os.ErrNotExist) || c.registered.Load() != 0 {
		t.Error("init started the agent")
	}
}

func agentLifecycle(t *testing.T, c *agentCLI) {
	t.Helper()
	// 当前目录是相对 PATH 项，不能执行该目录下的工具。
	if err := os.WriteFile(filepath.Join(c.home, "work", "codex"), []byte("#!/bin/sh\n: > ran\n"), 0o700); err != nil { //nolint:gosec // 隔离的可执行夹具。
		t.Fatal(err)
	}
	c.disconnect.Store(true)
	c.registerGate <- struct{}{}
	out := c.terminal(t, false)
	assertAgentText(t, out, c.server.URL, "已连接", "权限", "aris agent stop", "未发现")
	waitAgent(t, func() bool { return c.polls.Load() >= 2 && !c.read().Connected && !c.read().Sync.IsZero() })
	first := c.read()
	group, err := syscall.Getpgid(first.PID)
	if first.PID <= 0 || group != first.PID || err != nil || !wire.ValidTaskID(first.BootID) || first.CWD != filepath.Join(c.home, "work") {
		t.Fatalf("daemon was not detached: %+v %v", first, err)
	}
	assertAgentText(t, c.run(t, "status", true), "运行中", "重连", first.CWD, "心跳", "活动任务", "Codex", "Pi")
	assertAgentText(t, c.run(t, "start", true), "运行中", "已有实例", "重连")
	if c.registered.Load() != 1 || c.read().BootID != first.BootID {
		t.Fatal("duplicate daemon")
	}
	c.offerTask.Store(true)
	c.disconnect.Store(false)
	waitAgent(t, func() bool {
		state := c.read()
		return c.polls.Load() >= 4 && state.Heartbeat.After(first.Heartbeat) &&
			state.Connected && state.LastIssue == "unsupported"
	})
	if _, err := os.Stat(filepath.Join(first.CWD, "ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("ran untrusted tool")
	}
	for _, name := range []string{"status.json", "daemon.lock"} {
		info, err := os.Lstat(filepath.Join(c.dir, name))
		if err != nil || info.Mode() != 0o600 {
			t.Fatalf("invalid %s permissions: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(c.dir, "status.json"))
	device, deviceErr := os.ReadFile(filepath.Join(c.dir, "device"))
	if err != nil || deviceErr != nil || strings.Contains(string(raw), base64.RawURLEncoding.EncodeToString(device)) {
		t.Fatal("unsafe status")
	}
	assertAgentText(t, string(raw), first.BootID)
	assertAgentText(t, c.run(t, "stop", true), "已停止", "aris agent start")
	assertAgentText(t, c.run(t, "stop", true), "未运行", "aris agent start")
	assertAgentText(t, c.run(t, "status", true), "已停止", "aris agent logs")
	logs := c.run(t, "logs", true)
	assertAgentText(t, logs, "disconnected", pollTrace, "reconnected", "task_failed", "unsupported", "stopped", `"pid": `)
	for line := range strings.SplitSeq(logs, "\n") {
		if strings.Contains(line, "task_") {
			assertAgentText(t, line, `"action": "send"`)
		}
		if strings.Contains(line, "task_failed") || strings.Contains(line, "registered") {
			assertAgentText(t, line, `"duration": `)
		}
	}
	if c.offline.Load() != 1 {
		t.Fatalf("offline calls: %d", c.offline.Load())
	}
	got := c.events(t)
	if slices.Index(got, "disconnected:network") >= slices.Index(got, "reconnected") {
		t.Fatalf("unexpected reconnect order: %v", got)
	}
	slices.Sort(got)
	want := []string{
		"disconnected:network", "reconnected", "registered", "started", "stopped",
		"task_failed:codex:unsupported", "task_started:codex", "tool_missing:codex", "tool_missing:pi",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("repeated start, failure or heartbeat: %v", got)
	}
}

func agentInvalidDevice(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "device"), []byte("private-invalid-device"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := c.run(t, "start", false)
	assertAgentText(t, out, "Aris Agent · 启动失败", "文件权限", "aris agent status", "aris agent logs")
	if c.registered.Load() != 0 {
		t.Error("registered invalid device")
	}
	if got := c.events(t); !slices.Equal(got, []string{"started", "registration_failed:local", "stopped"}) {
		t.Fatal(got)
	}
}

func agentInvalidURL(t *testing.T, c *agentCLI) {
	t.Helper()
	c.save(t, "http://private-user:private-password@example.invalid", daemonTestKey)
	out := c.run(t, "start", false)
	assertAgentText(t, out, "地址", "aris init")
	if _, err := os.Stat(filepath.Join(c.dir, "device")); !errors.Is(err, os.ErrNotExist) {
		t.Error("created device for invalid configuration")
	}
}

func agentDenied(t *testing.T, c *agentCLI) {
	t.Helper()
	c.reject.Store(true)
	out := c.run(t, "start", false)
	assertAgentText(t, out, "[1/2]", c.server.URL, "[2/2]", "启动失败", "认证")
	assertAgentText(t, out, "aris agent logs")
	if strings.Contains(out, registrationTrace) || strings.Contains(out, "已连接") || c.registered.Load() != 1 {
		t.Fatal("wrong register result")
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if got := c.events(t); !slices.Equal(got, []string{"started", "registration_failed:auth", "stopped"}) {
		t.Fatal(got)
	}
	assertAgentText(t, c.run(t, "logs", true), "registration_failed", registrationTrace)
	c.assertStartRejectedEN(t, "authentication", "aris init")
	if got := c.events(t); len(got) != 6 || got[4] != "registration_failed:auth" {
		t.Fatal(got)
	}
}

func (c *agentCLI) assertStartRejectedEN(t *testing.T, want ...string) {
	t.Helper()
	cmd := c.command(t.Context(), "agent", "start")
	cmd.Env = append(cmd.Env, "ARIS_LANG=en")
	english, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("unexpected successful start")
	}
	assertAgentText(t, string(english), want...)
}

func holdAgentDir(t *testing.T, c *agentCLI) *os.File {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return dir
}

func agentParentBlocked(t *testing.T, c *agentCLI) {
	t.Helper()
	holdAgentDir(t, c)
	cmd, _ := startWhileBlocked(t, c)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected interrupted parent")
	}
	waitAgent(t, func() bool { return strings.Contains(c.run(t, "status", true), "已停止") })
	if c.registered.Load() != 0 {
		t.Fatal("orphan tried to register")
	}
}

func startWhileBlocked(t *testing.T, c *agentCLI) (cmd *exec.Cmd, boot string) {
	t.Helper()
	cmd = c.command(t.Context(), "agent", "start")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool {
		raw, _ := os.ReadFile(filepath.Join(c.dir, "daemon.lock"))
		boot = string(raw)
		return wire.ValidTaskID(boot)
	})
	return cmd, boot
}

func stopDuringStart(t *testing.T, c *agentCLI, cmd *exec.Cmd) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err := c.command(ctx, "agent", "stop").Run()
	if err != nil {
		_ = cmd.Process.Kill()
	}
	if startErr := cmd.Wait(); err != nil || startErr == nil || c.polls.Load() != 0 {
		t.Fatalf("stop failed during startup: stop %v, start %v, polls %d", err, startErr, c.polls.Load())
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
}

func agentStopBlocked(t *testing.T, c *agentCLI) {
	t.Helper()
	holdAgentDir(t, c)
	cmd, _ := startWhileBlocked(t, c)
	stopDuringStart(t, c, cmd)
	if c.registered.Load() != 0 {
		t.Fatal("registered while waiting for device lock")
	}
}

func agentStopBeforeRegister(t *testing.T, c *agentCLI) {
	t.Helper()
	dir := holdAgentDir(t, c)
	c.registerGate <- struct{}{}
	cmd, boot := startWhileBlocked(t, c)
	if err := os.WriteFile(filepath.Join(c.dir, "stop-"+boot), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || c.registered.Load() != 0 {
		t.Fatalf("registered after stop: start %v, registrations %d", err, c.registered.Load())
	}
}

func agentStopRegister(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd, _ := startWhileBlocked(t, c)
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	stopDuringStart(t, c, cmd)
	if got := c.events(t); !slices.Equal(got, []string{"started", "stopped"}) {
		t.Fatalf("cancellation recorded as registration error: %v", got)
	}
}

func agentStopConfirm(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd, _ := startWhileBlocked(t, c)
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	if err := cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGCONT)
		if err := cmd.Wait(); err == nil {
			t.Error("parent acknowledged stopped daemon")
		}
	}()
	c.registerGate <- struct{}{}
	waitAgent(t, func() bool { return c.read().PID > 0 })
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := c.command(ctx, "agent", "stop").Run(); err != nil {
		t.Fatal(err)
	}
	if c.polls.Load() != 0 || c.offline.Load() != 1 {
		t.Fatalf("polls %d, offline %d", c.polls.Load(), c.offline.Load())
	}
}

func startBeforeLockChange(t *testing.T, c *agentCLI) localStatus {
	t.Helper()
	c.blockPoll.Store(true)
	c.start(t)
	waitAgent(t, func() bool { return c.polls.Load() > 0 })
	old := c.read()
	t.Cleanup(func() {
		if c.offline.Load() == 0 {
			_ = os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600)
			waitAgent(t, func() bool { return c.offline.Load() > 0 })
		}
	})
	return old
}

func agentLockOverwritten(t *testing.T, c *agentCLI) {
	t.Helper()
	startBeforeLockChange(t, c)
	if err := os.WriteFile(filepath.Join(c.dir, "daemon.lock"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool {
		out, err := c.command(t.Context(), "agent", "status").Output()
		return c.offline.Load() == 1 && err == nil && strings.Contains(string(out), "已停止")
	})
}

func agentLockReplaced(t *testing.T, c *agentCLI) {
	t.Helper()
	old := startBeforeLockChange(t, c)
	lock := filepath.Join(c.dir, "daemon.lock")
	if err := os.Rename(lock, lock+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte(old.BootID), 0o600); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	waitAgent(t, func() bool { return c.offline.Load() == 1 && c.polls.Load() == 2 })
	if current := c.read(); current.BootID == old.BootID || current.PID == old.PID {
		t.Fatal("old daemon overwrote new status")
	}
	assertAgentText(t, c.run(t, "status", true), "运行中")
	c.run(t, "stop", true)
	if c.offline.Load() != 2 {
		t.Fatal("replacement daemon failed to stop")
	}
}

func agentTimeout(t *testing.T, c *agentCLI) {
	t.Helper()
	dir := holdAgentDir(t, c)
	before := time.Now()
	assertAgentText(t, c.run(t, "start", false), "超时")
	if time.Since(before) < 9*time.Second {
		t.Fatal("did not wait for startup deadline")
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if c.registered.Load() != 0 {
		t.Fatal("orphan registered after timeout")
	}
}

func agentParentExit(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd := c.command(t.Context(), "agent", "start")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected interrupted parent")
	}
	c.registerGate <- struct{}{}
	waitAgent(t, func() bool { return strings.Contains(c.run(t, "status", true), "已停止") })
	if c.polls.Load() != 0 {
		t.Fatal("orphan accepted work")
	}
}

func agentConcurrentStart(t *testing.T, c *agentCLI) {
	t.Helper()
	one := c.command(t.Context(), "agent", "start")
	if err := one.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	two := c.command(t.Context(), "agent", "start")
	if err := two.Start(); err != nil {
		t.Fatal(err)
	}
	c.registerGate <- struct{}{}
	if err := one.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := two.Wait(); err != nil {
		t.Fatal(err)
	}
	if c.registered.Load() != 1 {
		t.Fatal("duplicate registration")
	}
}

func agentStale(t *testing.T, c *agentCLI) {
	t.Helper()
	c.start(t)
	old := c.read()
	c.run(t, "stop", true)
	unrelated := exec.CommandContext(t.Context(), "/bin/cat")
	input, err := unrelated.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := unrelated.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close(); _ = unrelated.Wait() }()
	old.PID = unrelated.Process.Pid
	raw, err := sonic.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "status.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c.run(t, "stop", true)
	c.disconnect.Store(true)
	c.start(t)
	boot := c.read().BootID
	if !wire.ValidTaskID(boot) || boot == old.BootID {
		t.Fatal("stale boot reused")
	}
	if err := os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	count := c.polls.Load()
	waitAgent(t, func() bool { return c.polls.Load() > count })
	current := c.read()
	if err := unrelated.Process.Signal(syscall.Signal(0)); err != nil || current.BootID != boot || current.PID <= 1 {
		t.Fatal("wrong process stopped")
	}
	if err := syscall.Kill(current.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.offline.Load() == 2 })
	c.run(t, "stop", true)
}

func agentConfigChange(t *testing.T, c *agentCLI) {
	t.Helper()
	tool := []byte("#!/bin/sh\necho private-stderr >&2\necho 1.5.0\n")
	if err := os.WriteFile(filepath.Join(c.home, "bin", "pi"), tool, 0o700); err != nil { //nolint:gosec // 受控测试工具。
		t.Fatal(err)
	}
	nativeDir := filepath.Join(c.home, ".pi", "agent", "sessions", "work")
	if err := os.MkdirAll(nativeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(nativeDir, "private-session.jsonl")
	if err := os.WriteFile(path, []byte("private-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.start(t), "Pi")
	waitAgent(t, func() bool { return c.polls.Load() > 0 && c.read().Pi.Skipped == 1 })
	assertAgentText(t, c.run(t, "status", true), "Pi", "跳过 1")
	var requests atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer other.Close()
	c.save(t, other.URL, "private-new-key")
	waitAgent(t, func() bool { return c.offline.Load() == 1 })
	c.run(t, "stop", true)
	if requests.Load() != 0 {
		t.Error("agent used the new credentials")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "private-content\n" {
		t.Fatal("native file was modified")
	}
	got := c.events(t)
	if !slices.Contains(got, "tool_degraded:pi") || got[len(got)-2] != "config_changed" ||
		slices.Index(got, "config_changed") != len(got)-2 {
		t.Fatal(got)
	}
}

// 使用独立伪终端。script 退出后终端关闭，后续心跳只能由独立会话发出。
func (c *agentCLI) terminal(t *testing.T, init bool) string {
	t.Helper()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	args := []string{"-q", "/dev/null", c.binary, "agent", "start"}
	action := `exec "$ARIS_TEST_CLIENT" agent start`
	if init {
		args = []string{"-q", "/dev/null", c.binary, "init", "--host", c.server.URL}
		action = `exec "$ARIS_TEST_CLIENT" init --host "$ARIS_TEST_HOST"`
	}
	if runtime.GOOS == "linux" {
		args = []string{"-qec", action, "/dev/null"}
	}
	cmd := exec.CommandContext(ctx, script, args...)
	base := c.command(ctx)
	cmd.Env = base.Env
	cmd.Env = append(cmd.Env, "SHELL=/bin/sh", "TERM=dumb", "ARIS_TEST_CLIENT="+c.binary, "ARIS_TEST_HOST="+c.server.URL)
	if init {
		cmd.Env = append(cmd.Env, "ARIS_API_KEY="+daemonTestKey)
	}
	cmd.Dir = base.Dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("terminal: %v %s", err, out)
	}
	return string(out)
}

func agentConfigRace(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd := c.command(t.Context(), "agent", "start")
	output, err := os.CreateTemp(c.home, "notice")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	cmd.Stdout = output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	notice, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	c.save(t, c.server.URL, "private-replaced")
	c.registerGate <- struct{}{}
	if err := cmd.Wait(); err == nil {
		t.Fatal("accepted registration with a changed configuration")
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if c.polls.Load() != 0 || c.offline.Load() != 1 {
		t.Fatalf("polls %d, offline %d", c.polls.Load(), c.offline.Load())
	}
	assertAgentText(t, string(notice), c.server.URL, "权限", "aris agent stop")
	if got := c.events(t); !slices.Equal(got, []string{"started", "config_changed", "stopped"}) {
		t.Fatalf("registration should not be announced after a configuration change: %v", got)
	}
}

func agentStartDirRace(t *testing.T, c *agentCLI) {
	t.Helper()
	cmd, _ := startWhileBlocked(t, c)
	waitAgent(t, func() bool { return c.registered.Load() == 1 })
	if err := os.Rename(cmd.Dir, cmd.Dir+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cmd.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c.registerGate <- struct{}{}
	if err := cmd.Wait(); err == nil || c.polls.Load() != 0 || c.offline.Load() != 1 {
		t.Fatalf("启动目录已替换，start %v，poll %d，offline %d", err, c.polls.Load(), c.offline.Load())
	}
	assertAgentText(t, c.run(t, "status", true), "已停止")
	if got := c.events(t); !slices.Equal(got, []string{"started", "registration_failed:local", "stopped"}) {
		t.Fatalf("目录被替换应记录本机启动失败：%v", got)
	}
}

// 暂停测试自己启动的守护进程，固定配置变化到原批次释放锁之间的窗口。
func holdRunningAgent(t *testing.T, c *agentCLI) localStatus {
	t.Helper()
	c.start(t)
	waitAgent(t, func() bool { return c.polls.Load() > 0 })
	old := c.read()
	if old.PID <= 1 || syscall.Kill(old.PID, syscall.SIGSTOP) != nil {
		t.Fatal("无法暂停测试进程")
	}
	t.Cleanup(func() { _ = syscall.Kill(old.PID, syscall.SIGCONT) })
	return old
}

func agentOldConfig(t *testing.T, c *agentCLI) {
	t.Helper()
	holdRunningAgent(t, c)
	c.save(t, c.server.URL, "private-different-key")
	assertAgentText(t, c.run(t, "start", false), "重试")
	c.assertStartRejectedEN(t, "configuration changed", "try again")
	if c.registered.Load() != 1 {
		t.Fatal("旧进程未退出前不能重复注册")
	}
}

func agentStopping(t *testing.T, c *agentCLI) {
	t.Helper()
	old := holdRunningAgent(t, c)
	if err := os.WriteFile(filepath.Join(c.dir, "stop-"+old.BootID), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	assertAgentText(t, c.run(t, "start", false), "重试")
	c.assertStartRejectedEN(t, "stopping", "try again")
}

func agentStaleLock(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "daemon.lock"), []byte(strings.Repeat("old", 20)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	c.run(t, "stop", true)
}

func agentCancelScan(t *testing.T, c *agentCLI) {
	t.Helper()
	c.blockPoll.Store(true)
	tool := []byte("#!/bin/sh\n[ -z \"$ARIS_AGENT_CHILD\" ] || exit 2\necho $$ > \"$HOME/child\"\nexec /bin/cat\n")
	if err := os.WriteFile(filepath.Join(c.home, "bin", "pi"), tool, 0o700); err != nil { //nolint:gosec // 受控的扫描进程。
		t.Fatal(err)
	}
	c.start(t)
	var pid int
	waitAgent(t, func() bool {
		raw, _ := os.ReadFile(filepath.Join(c.home, "child"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		return pid > 1 && c.polls.Load() > 0
	})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if err := c.command(ctx, "agent", "stop").Run(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || c.offline.Load() != 1 {
		t.Fatal("tool still alive or did not go offline")
	}
	for _, code := range c.events(t) {
		if strings.HasPrefix(code, "disconnected") || strings.HasPrefix(code, "sync_failed") || code == "tool_degraded:pi" {
			t.Fatalf("cancellation recorded as a failure: %s", code)
		}
	}
}

func agentLockSymlink(t *testing.T, c *agentCLI) {
	t.Helper()
	if err := os.Mkdir(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(c.home, ".aris", "config.json")
	if err := os.Symlink(target, filepath.Join(c.dir, "daemon.lock")); err != nil {
		t.Fatal(err)
	}
	c.run(t, "start", false)
	if raw, err := os.ReadFile(target); err != nil || !strings.Contains(string(raw), daemonTestKey) || c.registered.Load() != 0 {
		t.Fatal("followed unsafe lock file")
	}
	if _, err := os.Lstat(filepath.Join(c.dir, "agent.log")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("log created without daemon lock")
	}
}
