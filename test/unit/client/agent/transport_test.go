// Package agent_test 覆盖本机身份与 CLI 出站请求边界。
package agent_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/config"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

const (
	transportBoot = "20d450ee-6e85-4b1a-b40c-4538b2ad2bf3"
	transportPoll = "1206f674-2c72-450a-a174-64d5c1745889"
	transportTask = "ed2341cf-1f19-457c-a8e9-e53e6eaf3376"
)

//nolint:paralleltest // 超时用例在虚拟时钟中短暂替换默认 HTTP 传输。
func TestAgentTransport(t *testing.T) {
	t.Run("设备持久化与并发首次启动", transportDevice)
	t.Run("损坏身份保留原件", transportDamagedDevice)
	t.Run("设备和目录拒绝链接", transportDeviceLinks)
	t.Run("五种操作和普通命令隔离", transportRequests)
	t.Run("轮询缺字段或包含非法任务", transportInvalidPoll)
	t.Run("限制地址和重定向", transportAddress)
	t.Run("回环请求绕过代理", transportLoopbackProxy)
	t.Run("清单页数与提交标记一致", transportReportAck)
	t.Run("失败分类与响应上限", transportErrors)
	t.Run("长轮询和普通请求的超时", func(t *testing.T) {
		synctest.Test(t, transportTimeouts)
	})
}

func TestAgentTraceClassification(t *testing.T) {
	t.Parallel()
	const id = "33333333-3333-4333-a333-333333333333"
	for _, tc := range []struct {
		status int
		body   string
		kind   error
		retry  bool
	}{
		{status: http.StatusUnauthorized, body: "private-body", kind: ierr.ErrUnauthorized},
		{status: http.StatusTooManyRequests, kind: ierr.ErrTooManyRequests, retry: true},
		{status: http.StatusOK, body: `{"error":{"code":10002,"message":"private-text"}}`, kind: ierr.ErrNoPermission},
		{status: http.StatusOK, body: `{"task":null}`, kind: ierr.ErrProxyResponse},
		{status: http.StatusOK, body: `private-malformed`, kind: ierr.ErrProxyResponse},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Trace-Id", id)
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		t.Cleanup(server.Close)
		_, err := transportClient(t, server.URL).Poll(t.Context(), wire.PollInput{BootID: transportBoot})
		if !errors.Is(err, tc.kind) || api.IsAgentRetryable(err) != tc.retry {
			t.Errorf("wrong classification for status %d", tc.status)
		}
		if api.TraceID(err) != id || strings.Contains(err.Error(), "private") {
			t.Errorf("unsafe or missing trace for status %d", tc.status)
		}
	}
}

func TestAgentProtocolRejected(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	binary := filepath.Join(home, "aris")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/client") //nolint:gosec // 输出到测试私有临时目录。
	build.Dir = "../../../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build client: %v: %s", err, out)
	}
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		var registration wire.RegisterInput
		if r.URL.Path != "/api/cli/v1/agent/register" || sonic.ConfigDefault.NewDecoder(r.Body).Decode(&registration) != nil ||
			registration.ProtocolVersion != 2 {
			t.Error("仅允许 v2 注册请求，不可降级")
		}
		http.Error(w, "PRIVATE_CANARY", http.StatusBadRequest)
	}))
	defer server.Close()
	cfg := config.Config{Host: server.URL, APIKey: "PRIVATE_CANARY"}
	if err := config.NewStore(config.Paths{Root: filepath.Join(home, ".aris")}).Save(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lang string
		want []string
	}{
		{"zh", []string{"在线", "工具输入输出", "公开思考", "短期回放", "升级", "服务端", "v2"}},
		{"en", []string{"online", "tool inputs and outputs", "visible reasoning", "replay", "upgrade", "server", "v2"}},
	} {
		attempts.Store(0)
		cmd := exec.CommandContext(t.Context(), binary, "agent", "start") //nolint:gosec // 仅执行本次构建的临时客户端。
		cmd.Dir = home
		cmd.Env = []string{"HOME=" + home, "PATH=" + home, "ARIS_NO_UPDATE_CHECK=1", "ARIS_LANG=" + tc.lang}
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil || attempts.Load() != 1 || strings.Contains(text, "PRIVATE_CANARY") {
			t.Fatal("旧版服务端拒绝注册时必须安全停止且不重试")
		}
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("启动授权或版本提示缺少 %s", want)
			}
		}
	}
}

func transportDevice(t *testing.T) {
	t.Helper()
	root := filepath.Join(t.TempDir(), ".aris")
	store := config.NewStore(config.Paths{Root: root})
	cfg := config.Config{Host: "https://example.invalid", APIKey: "test-only"}
	if err := store.Save(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	var devices [8][32]byte
	var wg sync.WaitGroup
	for i := range devices {
		wg.Go(func() {
			id, err := agent.LoadDevice(root)
			if err != nil {
				t.Error(err)
			}
			devices[i] = id
		})
	}
	wg.Wait()
	device, err := agent.LoadDevice(root)
	if err != nil || device == [32]byte{} {
		t.Fatalf("load device on restart: %v", err)
	}
	for _, id := range devices {
		if id != device {
			t.Fatal("concurrent startup changed device")
		}
	}
	dir := filepath.Join(root, "agent")
	path := filepath.Join(dir, "device")
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, device[:]) {
		t.Fatalf("expected 32 raw bytes: %v", err)
	}
	for name, mode := range map[string]os.FileMode{dir: os.ModeDir | 0o700, path: 0o600} {
		if info, err := os.Lstat(name); err != nil || info.Mode() != mode {
			t.Fatalf("unexpected device permissions: %v %v", info, err)
		}
	}
	if got, err := store.Load(t.Context()); err != nil || got != cfg {
		t.Fatalf("configuration changed: %v", err)
	}
}

func transportDamagedDevice(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "agent")
	path := filepath.Join(dir, "device")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{0, 31, 33, 32} {
		raw := bytes.Repeat([]byte{23}, size)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if size == 32 {
			if err := os.Chmod(path, 0o400); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := agent.LoadDevice(root); err == nil {
			t.Fatalf("accepted invalid device of length %d", size)
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("overwrote invalid device: %v", err)
		}
	}
}

func transportDeviceLinks(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "agent")
	path := filepath.Join(dir, "device")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "other")
	if err := os.WriteFile(target, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.LoadDevice(root); err == nil {
		t.Fatal("accepted device symlink")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.LoadDevice(root); err == nil {
		t.Fatal("accepted hard link to shared identity")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), ".aris")
	private := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{root, link} {
		if _, err := agent.LoadDevice(base); err == nil {
			t.Fatal("accepted directory symlink")
		}
	}
}

func transportClient(t *testing.T, host string) *api.AgentClient {
	t.Helper()
	client, err := api.NewAgentClient(host, "test-only", [32]byte{255, 253, 254})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func transportBody(t *testing.T, req *http.Request) map[string]sonic.NoCopyRawMessage {
	t.Helper()
	wantDevice := [32]byte{255, 253, 254}
	if req.Method != http.MethodPost || req.Header.Get("Content-Type") != "application/json" ||
		req.Header.Get("X-Aris-Device") != base64.RawURLEncoding.EncodeToString(wantDevice[:]) {
		t.Error("wrong method, content type or device")
	}
	data, err := io.ReadAll(req.Body)
	var fields map[string]sonic.NoCopyRawMessage
	if err != nil || sonic.Unmarshal(data, &fields) != nil || string(fields["bootId"]) != `"`+transportBoot+`"` {
		t.Error("missing bootId")
	}
	return fields
}

func transportServer(t *testing.T) *httptest.Server {
	t.Helper()
	poll, err := os.ReadFile("fixtures/poll.json")
	if err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1700000000, 0).UTC()
	register := wire.RegisterResult{
		MachineID: strings.Repeat("a", 64), ServerTime: when, HeartbeatSeconds: 15, OfflineSeconds: 60,
		CatalogRevisions: map[string]int64{"codex": 0, "pi": 0},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer test-only" {
			t.Error("missing bearer key")
		}
		if req.URL.Path == "/base/api/cli/v1/aris/client/check" {
			if req.Method != http.MethodGet || req.Header.Get("X-Aris-Device") != "" {
				t.Error("device leaked to existing CLI requests")
			}
			return
		}
		fields := transportBody(t, req)
		w.Header().Set("Content-Type", "application/json")
		var result any
		switch req.URL.Path {
		case "/base/api/cli/v1/agent/register":
			result = register
		case "/base/api/cli/v1/agent/report":
			if string(fields["baseRevision"]) != "0" || string(fields["part"]) != "0" {
				t.Error("omitted report zero fields")
			}
			result = wire.ReportResult{Generation: 1, NextPart: 1, Committed: true}
		case "/base/api/cli/v1/agent/poll":
			if string(fields["capacity"]) == "0" {
				result = wire.PollResult{ServerTime: when, Leases: []wire.Lease{}, CatalogRevisions: register.CatalogRevisions}
				break
			}
			_, _ = w.Write(poll)
			return
		case "/base/api/cli/v1/agent/event":
			result = wire.EventResult{AckSeq: 1, State: "succeeded"}
		case "/base/api/cli/v1/agent/offline":
			result = wire.OfflineResult{Offline: true}
		default:
			t.Errorf("unexpected endpoint %s", req.URL.Path)
			return
		}
		if err := sonic.ConfigDefault.NewEncoder(w).Encode(result); err != nil {
			t.Error(err)
		}
	}))
}

func transportRequests(t *testing.T) {
	t.Helper()
	server := transportServer(t)
	defer server.Close()
	host := server.URL + "/base/"
	client := transportClient(t, host)
	ctx := t.Context()
	registered, err := client.Register(ctx, wire.RegisterInput{
		BootID: transportBoot, Name: "test", OS: "linux", Arch: "arm64", Version: "dev", ProtocolVersion: 1,
	})
	if err != nil || registered.MachineID != strings.Repeat("a", 64) {
		t.Fatalf("register: %v", err)
	}
	report, err := client.Report(ctx, wire.ReportInput{
		BootID: transportBoot, Harness: "codex", Status: "ready", Generation: 1, Parts: 1,
		Capabilities: []string{}, Workspaces: []wire.Workspace{}, Sessions: []wire.Session{},
	})
	if err != nil || !report.Committed {
		t.Fatalf("report: %v", err)
	}
	input := wire.PollInput{BootID: transportBoot, PollID: transportPoll, ActiveTaskIDs: []string{}}
	idle, err := client.Poll(ctx, input)
	if err != nil || idle.Task != nil || idle.Leases == nil {
		t.Fatalf("heartbeat: %v", err)
	}
	input.PollID, input.Capacity = "20e334a3-830d-43bb-88c1-d4719c004729", 1
	got, err := client.Poll(ctx, input)
	if err != nil || got.Task == nil || got.Task.TaskID != transportTask || len(got.Leases) != 1 ||
		got.Leases[0].RemainingMs != 60000 || got.CatalogRevisions["codex"] != 12 {
		t.Fatalf("poll: %v", err)
	}
	ack, err := client.Event(ctx, wire.EventInput{
		BootID: transportBoot, TaskID: transportTask, Events: []wire.Event{{Seq: 1, Type: "done"}},
	})
	if err != nil || ack.AckSeq != 1 {
		t.Fatalf("event: %v", err)
	}
	offline, err := client.Offline(ctx, wire.OfflineInput{BootID: transportBoot})
	if err != nil || !offline.Offline {
		t.Fatalf("offline: %v", err)
	}
	if err := api.New(host, "test-only", nil).CheckAPIKey(ctx); err != nil {
		t.Fatal(err)
	}
}

func transportInvalidPoll(t *testing.T) {
	t.Helper()
	poll, err := os.ReadFile("fixtures/poll.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range []map[string]string{nil, {}, {"shell": "private"}} {
		var fields map[string]any
		if err := sonic.Unmarshal(poll, &fields); err != nil {
			t.Fatal(err)
		}
		if task == nil {
			delete(fields, "task")
		} else {
			fields["task"] = task
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = sonic.ConfigDefault.NewEncoder(w).Encode(fields)
		}))
		out, err := transportClient(t, server.URL).Poll(t.Context(), wire.PollInput{
			BootID: transportBoot, PollID: transportPoll, Capacity: 1, ActiveTaskIDs: []string{},
		})
		server.Close()
		if err == nil || out.Task != nil || strings.Contains(err.Error(), "private") {
			t.Errorf("accepted malformed poll, task present=%t", task != nil)
		}
	}
}

func transportAddress(t *testing.T) {
	t.Helper()
	for _, host := range []string{"https://example.invalid", "http://localhost", "http://127.0.0.2:8080", "http://[::1]"} {
		transportClient(t, host)
	}
	for _, host := range []string{
		"http://example.invalid", "http://localhost.example.invalid", "http://192.168.0.1", "https://",
		"https://user:secret@example.invalid", "http://127.0.0.1@other.invalid", "ftp://localhost",
		"https://example.invalid?secret=1", "https://example.invalid/#secret", "https://:443",
	} {
		if _, err := api.NewAgentClient(host, "test-only", [32]byte{}); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("accepted invalid address or leaked its contents")
		}
	}
	var received atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		received.Add(1)
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", target.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	client := transportClient(t, redirect.URL)
	_, err := client.Poll(t.Context(), wire.PollInput{BootID: transportBoot, PollID: transportPoll})
	if err == nil || api.IsAgentRetryable(err) || received.Load() != 0 {
		t.Fatal("followed redirect or scheduled retry")
	}
}

func transportLoopbackProxy(t *testing.T) {
	t.Helper()
	// net/http 缓存首次读取的环境代理。单独进程可在首次请求前设置本地假代理。
	if os.Getenv("ARIS_TEST_AGENT_PROXY") != "1" {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		test := "^" + strings.ReplaceAll(t.Name(), "/", "$/^") + "$"
		cmd := exec.CommandContext(t.Context(), self, "-test.run="+test) //nolint:gosec // 仅以固定子测试名重启当前测试二进制
		cmd.Env = append(os.Environ(), "ARIS_TEST_AGENT_PROXY=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("proxy child: %v\n%s", err, output)
		}
		return
	}
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	t.Setenv("REQUEST_METHOD", "")
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) { transportLoopbackServer(t, address) })
	}
	if count := proxied.Load(); count != 0 {
		t.Errorf("proxy received %d loopback requests", count)
	}
}

func transportLoopbackServer(t *testing.T, address string) {
	t.Helper()
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp", address)
	if err != nil {
		unsupported := errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT)
		if address == "[::1]:0" && (unsupported || errors.Is(err, syscall.EADDRNOTAVAIL)) {
			t.Skipf("系统不支持 IPv6 回环 %v", err)
		}
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		transportBody(t, req)
		_ = sonic.ConfigDefault.NewEncoder(w).Encode(wire.OfflineResult{Offline: true})
	}))
	_ = server.Listener.Close()
	server.Listener = listener
	server.Start()
	defer server.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{server.URL, "http://LOCALHOST:" + port, "http://LocalHost:" + port} {
		client := transportClient(t, host)
		if _, err := client.Offline(t.Context(), wire.OfflineInput{BootID: transportBoot}); err != nil {
			t.Errorf("loopback %s: %v", address, err)
		}
	}
}

func transportReportAck(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		parts     int
		next      int
		committed bool
		valid     bool
	}{
		{parts: 2, next: 1, committed: true},
		{parts: 1, next: 1, committed: false},
		{parts: 2, next: 1, committed: false, valid: true},
		{parts: 3, next: 2, committed: false, valid: true},
	} {
		ack := wire.ReportResult{Generation: 1, NextPart: tc.next, Committed: tc.committed}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = sonic.ConfigDefault.NewEncoder(w).Encode(ack)
		}))
		out, err := transportClient(t, server.URL).Report(t.Context(), wire.ReportInput{
			BootID: transportBoot, Harness: "codex", Status: "ready", Generation: 1, Parts: tc.parts,
			Capabilities: []string{}, Workspaces: []wire.Workspace{}, Sessions: []wire.Session{},
		})
		server.Close()
		if tc.valid {
			if err != nil || out != ack {
				t.Errorf("valid staged page rejected: %v", err)
			}
			continue
		}
		if !errors.Is(err, ierr.ErrProxyResponse) || out != (wire.ReportResult{}) {
			t.Errorf("accepted contradictory ack for %d parts: %+v", tc.parts, ack)
		}
	}
}

func transportErrors(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		status int
		code   int
		want   error
		retry  bool
	}{
		{status: 401, want: ierr.ErrUnauthorized},
		{status: 403, want: ierr.ErrNoPermission},
		{status: 429, want: ierr.ErrTooManyRequests, retry: true},
		{status: 503, want: ierr.ErrProxySend, retry: true},
		{status: 200, code: 10000, want: ierr.ErrProxySend, retry: true},
		{status: 200, code: 10001, want: ierr.ErrUnauthorized},
		{status: 200, code: 10002, want: ierr.ErrNoPermission},
		{status: 200, code: 10003, want: ierr.ErrDataNotExists},
		{status: 200, code: 10004, want: ierr.ErrDataExists},
		{status: 200, code: 10005, want: ierr.ErrTooManyRequests, retry: true},
		{status: 200, code: 10006, want: ierr.ErrBadRequest},
		{status: 200, code: 10009, want: ierr.ErrResourceLocked},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			if tc.code == 0 {
				_, _ = io.WriteString(w, "private")
				return
			}
			_ = sonic.ConfigDefault.NewEncoder(w).Encode(map[string]any{
				"offline": true, "error": map[string]any{"code": tc.code, "message": "private"},
			})
		}))
		client := transportClient(t, server.URL)
		out, err := client.Offline(t.Context(), wire.OfflineInput{BootID: transportBoot})
		server.Close()
		if !errors.Is(err, tc.want) || api.IsAgentRetryable(err) != tc.retry || out.Offline || strings.Contains(err.Error(), "private") {
			t.Errorf("unexpected result for %d/%d: %v", tc.status, tc.code, err)
		}
	}
	success, err := sonic.Marshal(wire.OfflineResult{Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		"null", "{}", "private", string(success) + "private", string(success) + strings.Repeat(" ", 1<<20),
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, body)
		}))
		_, err := transportClient(t, server.URL).Offline(t.Context(), wire.OfflineInput{BootID: transportBoot})
		server.Close()
		if err == nil || api.IsAgentRetryable(err) || strings.Contains(err.Error(), "private") {
			t.Errorf("accepted malformed response or leaked content: %v", err)
		}
	}
}

type stalledTransport struct{}

func (stalledTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	_ = req.Body.Close()
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func transportTimeouts(t *testing.T) {
	t.Helper()
	before := http.DefaultTransport
	http.DefaultTransport = stalledTransport{}
	t.Cleanup(func() { http.DefaultTransport = before })
	client := transportClient(t, "https://example.invalid")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	start := time.Now()
	_, err := client.Poll(ctx, wire.PollInput{BootID: transportBoot, PollID: transportPoll})
	if !api.IsAgentRetryable(err) || time.Since(start) != 25*time.Second {
		t.Fatalf("poll after %v: %v", time.Since(start), err)
	}
	start = time.Now()
	_, err = client.Offline(ctx, wire.OfflineInput{BootID: transportBoot})
	if !api.IsAgentRetryable(err) || time.Since(start) != 5*time.Second {
		t.Fatalf("ordinary request after %v: %v", time.Since(start), err)
	}
	cancel()
	_, err = client.Offline(ctx, wire.OfflineInput{BootID: transportBoot})
	if !errors.Is(err, context.Canceled) || api.IsAgentRetryable(err) {
		t.Fatalf("unexpected caller cancellation: %v", err)
	}
}
