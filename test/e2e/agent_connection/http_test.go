package agentconnection_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/api"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/query"
	democommand "github.com/hcd233/aris-mass/internal/application/demo/command"
	identityquery "github.com/hcd233/aris-mass/internal/application/identity/query"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/handler"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/jwt"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/middleware"
	"github.com/hcd233/aris-mass/internal/router"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	cliAgentPath    = "/api/cli/v1/agent"
	webAgentPath    = "/api/web/v1/agent"
	agentOwnerKey   = "sk-HTTP-test-agent-owner"
	agentOtherKey   = "sk-HTTP-test-agent-other"
	agentDemoKey    = "sk-HTTP-test-agent-demo"
	agentPendingKey = "sk-HTTP-test-agent-pending"
)

// 生产分组要求其他模块可取方法值。浏览器会加载当前用户，退出后登录页会查询 Demo 状态。
func agentRoutes(app *fiber.App, db *gorm.DB, client *redis.Client) huma.API {
	h := api.NewHumaAPI(app)
	store := cache.NewAgentStore(client)
	users := repository.NewUserRepository(db)
	user := identityquery.NewGetCurrentUserHandler(users)
	demo := democommand.NewDemoStatusHandler(repository.NewDemoConfigRepository(db), users)
	router.RegisterAPIRouter(h, router.APIRouterDependencies{
		DB: db, Cache: client,
		AccessSigner:      agentSigner(time.Hour),
		AgentHandler:      handler.NewAgentHandler(store, query.NewSubscriber(store)),
		ClientHandler:     handler.NewClientHandler(handler.ClientDependencies{}),
		PingHandler:       struct{ handler.PingHandler }{},
		TokenHandler:      struct{ handler.TokenHandler }{},
		Oauth2Handler:     struct{ handler.Oauth2Handler }{},
		UserHandler:       handler.NewUserHandler(handler.UserDependencies{GetCurrentUser: user}),
		DemoHandler:       handler.NewDemoHandler(handler.DemoHandlerDependencies{Status: demo}),
		APIKeyHandler:     struct{ handler.APIKeyHandler }{},
		SessionHandler:    struct{ handler.SessionHandler }{},
		EndpointHandler:   struct{ handler.EndpointHandler }{},
		ModelHandler:      struct{ handler.ModelHandler }{},
		UpstreamHandler:   struct{ handler.UpstreamHandler }{},
		AuditHandler:      struct{ handler.AuditHandler }{},
		CronHandler:       struct{ handler.CronHandler }{},
		TriggerHandler:    struct{ handler.TriggerHandler }{},
		OpenAIHandler:     struct{ handler.OpenAIHandler }{},
		PlaygroundHandler: struct{ handler.PlaygroundHandler }{},
		AnthropicHandler:  struct{ handler.AnthropicHandler }{},
		MetricsHandler:    struct{ handler.MetricsHandler }{},
		DatasetHandler:    struct{ handler.DatasetHandler }{},
	})
	return h
}

func checkAgentRoutes(t *testing.T, app *fiber.App, h huma.API) {
	t.Helper()
	planned := []string{
		"POST /api/cli/v1/agent/register", "POST /api/cli/v1/agent/report",
		"POST /api/cli/v1/agent/poll", "POST /api/cli/v1/agent/event",
		"POST /api/cli/v1/agent/offline", "GET /api/web/v1/agent/machine/list",
		"GET /api/web/v1/agent/catalog", "GET /api/web/v1/agent/task",
		"GET /api/web/v1/agent/task/latest", "GET /api/web/v1/agent/task/stream",
		"POST /api/web/v1/agent/task",
	}
	actual := []string{}
	for _, route := range app.GetRoutes(true) {
		if route.Method == http.MethodHead || !strings.Contains(route.Path, "/agent/") {
			continue
		}
		actual = append(actual, route.Method+" "+route.Path)
		path := h.OpenAPI().Paths[route.Path]
		if path == nil {
			t.Fatalf("missing OpenAPI path %s", route.Path)
		}
		operation := path.Get
		if route.Method == http.MethodPost {
			operation = path.Post
		}
		scheme := "jwtAuth"
		if strings.HasPrefix(route.Path, cliAgentPath) {
			scheme = "apiKeyAuth"
		}
		if operation == nil || len(operation.Security) != 1 {
			t.Fatalf("missing security for %s", route.Path)
		}
		if _, ok := operation.Security[0][scheme]; !ok || len(operation.Security[0]) != 1 {
			t.Fatalf("wrong security for %s", route.Path)
		}
	}
	slices.Sort(planned)
	slices.Sort(actual)
	if !slices.Equal(actual, planned) {
		t.Fatalf("expected eleven agent operations, got %v", actual)
	}
}

func agentSigner(ttl time.Duration) jwt.TokenSigner {
	key, duration := config.JwtAccessTokenSecret, config.JwtAccessTokenExpired
	config.JwtAccessTokenSecret, config.JwtAccessTokenExpired = "agent-test-only-secret", ttl
	signer := jwt.NewAccessTokenSigner()
	config.JwtAccessTokenSecret, config.JwtAccessTokenExpired = key, duration
	return signer
}
func agentJWT(t *testing.T, id uint, ttl time.Duration) string {
	t.Helper()
	token, err := agentSigner(ttl).EncodeToken(id)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func agentDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.ProxyAPIKey{}, &model.DemoConfig{}); err != nil {
		t.Fatal(err)
	}
	perms := []enum.Permission{enum.PermissionUser, enum.PermissionAdmin, enum.PermissionDemo, enum.PermissionPending}
	for i, p := range perms {
		user := model.User{ID: uint(i + 1), Name: string(p), Permission: p, GoogleBindID: string(p), GithubBindID: string(p)}
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
	}
	keys := []model.ProxyAPIKey{
		{Name: "first", UserID: 1, Key: agentOwnerKey},
		{Name: "second", UserID: 1, Key: agentOtherKey},
		{Name: "demo", UserID: 3, Key: agentDemoKey},
		{Name: "pending", UserID: 4, Key: agentPendingKey},
	}
	if err := db.Create(&keys).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

type agentHTTPResult struct {
	Header     http.Header
	StatusCode int
	Body       io.Reader
}

type agentHTTP struct {
	url         string
	db          *gorm.DB
	tracker     *inflight.Tracker
	http        *http.Client
	jwt, device string
}

func newAgentHTTP(t *testing.T, client *redis.Client) *agentHTTP {
	t.Helper()
	app := api.NewFiberApp()
	tracker := inflight.NewTracker()
	app.Use(middleware.TraceMiddleware(), middleware.CompressMiddleware(),
		middleware.LogMiddleware(middleware.LogMiddlewareConfig{}), middleware.InflightMiddleware(tracker))
	db := agentDB(t)
	h := agentRoutes(app, db, client)
	checkAgentRoutes(t, app, h)

	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Listener(listener, fiber.ListenConfig{DisableStartupMessage: true}) }()
	server := &agentHTTP{
		url:     "http://" + listener.Addr().String(),
		db:      db,
		tracker: tracker,
		http:    &http.Client{Timeout: 8 * time.Second},
		jwt:     agentJWT(t, 1, time.Hour),
		device:  base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{255}, 32)),
	}
	t.Cleanup(func() {
		server.http.CloseIdleConnections()
		if err := app.ShutdownWithTimeout(5 * time.Second); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return server
}

func agentJSON(t *testing.T, input any) []byte {
	t.Helper()
	raw, err := sonic.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (a *agentHTTP) request(t *testing.T, path, auth, token string, body []byte) agentHTTPResult {
	t.Helper()
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(t.Context(), method, a.url+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	if token != "" {
		req.Header.Set("X-Aris-Device", token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.Contains(path, "/stream?") {
		req.Header.Set("Accept-Encoding", "gzip, br")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return agentHTTPResult{Header: resp.Header, StatusCode: resp.StatusCode, Body: resp.Body}
}

func agentBody(t *testing.T, resp agentHTTPResult) []byte {
	t.Helper()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sonic.Get(data, "data"); err == nil {
		t.Fatal("agent response must be unwrapped")
	}
	return data
}

func agentRejected(t *testing.T, resp agentHTTPResult, status, code int) []byte {
	t.Helper()
	body := agentBody(t, resp)
	if resp.Header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Errorf("error reply must be uncached JSON, got %v", resp.Header)
	}
	var envelope dto.CommonRsp
	if err := sonic.Unmarshal(body, &envelope); err != nil || envelope.Error == nil || envelope.Error.Code != code || resp.StatusCode != status {
		t.Fatalf("expected status %d, error %d, got %d %v (%v)", status, code, resp.StatusCode, envelope.Error, err)
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "ndjson") {
		t.Fatal("failed handshake returned stream headers")
	}
	return body
}

func agentSuccess[T any](t *testing.T, resp agentHTTPResult) T {
	t.Helper()
	body := agentBody(t, resp)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("bad response %d %v", resp.StatusCode, resp.Header)
	}
	if _, err := sonic.Get(body, "error"); err == nil {
		t.Fatalf("unexpected agent error %s", body)
	}
	var value T
	if err := sonic.Unmarshal(body, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func (a *agentHTTP) cli(t *testing.T, path string, raw []byte) agentHTTPResult {
	t.Helper()
	return a.request(t, cliAgentPath+path, agentOwnerKey, a.device, raw)
}

func (a *agentHTTP) web(t *testing.T, path string, raw []byte) agentHTTPResult {
	t.Helper()
	return a.request(t, webAgentPath+path, a.jwt, "", raw)
}

func agentStream(t *testing.T, resp agentHTTPResult, id string, seqs ...int64) time.Time {
	t.Helper()
	h := resp.Header
	if resp.StatusCode != http.StatusOK || h.Get("Content-Type") != "application/x-ndjson" ||
		h.Get("Cache-Control") != "no-store" || h.Get("X-Accel-Buffering") != "no" || h.Get("Content-Encoding") != "" {
		t.Fatalf("bad stream %d %v", resp.StatusCode, h)
	}
	r := bufio.NewReader(resp.Body)
	var first time.Time
	for _, seq := range seqs {
		raw, err := r.ReadBytes('\n')
		if first.IsZero() {
			first = time.Now()
		}
		var event wire.StreamEvent
		if err != nil || sonic.Unmarshal(raw, &event) != nil || event.TaskID != id || event.Seq != seq {
			t.Fatalf("want seq %d, got %d, err %v", seq, event.Seq, err)
		}
	}
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatalf("stream not closed: %v", err)
	}
	return first
}

//nolint:paralleltest // 真实路由夹具需要隔离全局签名配置。
func TestAgentMachineProtocolVersion(t *testing.T) {
	a := newAgentHTTP(t, agentRedis(t))
	type machineList struct {
		Machines []map[string]sonic.NoCopyRawMessage `json:"machines"`
	}
	for _, version := range []int{1, 2, 1} {
		reg := wire.RegisterInput{
			BootID: uuid.NewString(), Name: "demo", OS: "darwin", Arch: "arm64", Version: "same", ProtocolVersion: version,
		}
		agentSuccess[wire.RegisterResult](t, a.cli(t, "/register", agentJSON(t, reg)))
		list := agentSuccess[machineList](t, a.web(t, "/machine/list", nil))
		if len(list.Machines) != 1 {
			t.Fatal(list)
		}
		value, present := list.Machines[0]["protocolVersion"]
		if version == 2 && string(value) != "2" {
			t.Errorf("v2 registration missing protocolVersion: %s", value)
		}
		if version == 1 && present {
			t.Errorf("v1 registration should omit protocolVersion: %s", value)
		}
		offline := wire.OfflineInput{BootID: reg.BootID}
		agentSuccess[wire.OfflineResult](t, a.cli(t, "/offline", agentJSON(t, offline)))
	}
}

//nolint:paralleltest // 临时替换全局日志以捕获真实请求；子测试按同一台机器的操作顺序执行。
func TestAgentHTTP(t *testing.T) {
	core, logs := observer.New(zap.InfoLevel)
	original := *logger.Logger()
	*logger.Logger() = *zap.New(core)
	t.Cleanup(func() { *logger.Logger() = original })
	client := agentRedis(t)
	a := newAgentHTTP(t, client)
	raw, err := os.ReadFile("fixtures/requests/register.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("鉴权凭据互斥且仅新分组限制普通用户", func(t *testing.T) {
		for _, key := range []string{"", "revoked-key", agentDemoKey, a.jwt} {
			resp := a.request(t, cliAgentPath+"/register", key, a.device, raw)
			agentRejected(t, resp, 401, 10001)
		}
		resp := a.request(t, cliAgentPath+"/register", agentPendingKey, a.device, raw)
		agentRejected(t, resp, 200, 10002)
		if check := a.request(t, "/api/cli/v1/aris/client/check", agentPendingKey, "", nil); check.StatusCode != 204 {
			t.Fatalf("legacy check rejected with %d", check.StatusCode)
		}
		for _, key := range []string{"", agentOwnerKey, agentJWT(t, 1, -time.Minute)} {
			agentRejected(t, a.request(t, webAgentPath+"/machine/list", key, "", nil), 200, 10001)
		}
		for _, id := range []uint{3, 4} {
			agentRejected(t, a.request(t, webAgentPath+"/machine/list", agentJWT(t, id, time.Hour), "", nil), 200, 10002)
		}
		for _, device := range []string{"", a.device + "=", a.device[:42], a.device[:42] + "9", strings.Repeat("+", 43)} {
			resp := a.request(t, cliAgentPath+"/register", agentOwnerKey, device, raw)
			agentRejected(t, resp, 200, 10006)
		}
		store := cache.NewAgentStore(client)
		h := handler.NewAgentHandler(store, query.NewSubscriber(store))
		if _, err := h.HandleMachines(t.Context(), &dto.EmptyReq{}); err == nil {
			t.Fatal("missing user accepted")
		}
		if _, err := h.HandleRegister(t.Context(), &dto.AgentRegisterReq{DeviceToken: a.device, Body: &wire.RegisterInput{}}); err == nil {
			t.Fatal("missing API key accepted")
		}
	})
	register := agentSuccess[wire.RegisterResult](t, a.cli(t, "/register", raw))
	digest := sha256.Sum256(bytes.Repeat([]byte{255}, 32))
	if register.MachineID != hex.EncodeToString(digest[:]) || register.ServerTime.IsZero() {
		t.Fatal("unexpected machine identity or missing server time")
	}
	page := catalogFixture(t)
	page.BaseRevision = 0
	page.Workspaces[0].Path = "/private/http-workspace"
	page.Sessions[0].Title = "sensitive-agent-title"
	poll := wire.PollInput{BootID: page.BootID, PollID: uuid.NewString(), ActiveTaskIDs: []string{}}
	events := eventFixture(t)
	events.Events[1].Text = "private-agent-question"
	events.Events[2].Text = "private-agent-answer"
	invalid := agentJSON(t, map[string]string{"model": "secret-model", "text": "secret-message", "userId": "1"})
	t.Run("拒绝超限原始正文、缺失字段、错误密钥及敏感字段", func(t *testing.T) {
		for path, input := range map[string][]byte{"/report": agentJSON(t, page), "/event": agentJSON(t, events)} {
			input = append(input, bytes.Repeat([]byte{' '}, (256<<10)+1-len(input))...)
			agentRejected(t, a.cli(t, path, input), 200, 10006)
		}
		for _, key := range []string{"part", "baseRevision", "capacity"} {
			path, body := "/report", agentJSON(t, page)
			if key == "capacity" {
				path, body = "/poll", agentJSON(t, poll)
			}
			var fields map[string]sonic.NoCopyRawMessage
			if err := sonic.Unmarshal(body, &fields); err != nil {
				t.Fatal(err)
			}
			delete(fields, key)
			agentRejected(t, a.cli(t, path, agentJSON(t, fields)), 200, 10006)
			fields[key] = sonic.NoCopyRawMessage("null")
			agentRejected(t, a.cli(t, path, agentJSON(t, fields)), 200, 10006)
		}
		wrongKey := a.request(t, cliAgentPath+"/poll", agentOtherKey, a.device, agentJSON(t, poll))
		agentRejected(t, wrongKey, 200, 10002)
		rejected := agentRejected(t, a.web(t, "/task", invalid), 200, 10006)
		if bytes.Contains(rejected, []byte("secret-")) {
			t.Fatal("validation leaked body")
		}
		rejected = agentRejected(t, a.web(t, "/task/stream?id="+events.TaskID+"&after=secret-query", nil), 200, 10006)
		if bytes.Contains(rejected, []byte("secret-query")) {
			t.Fatal("validation leaked query")
		}
	})
	if got := agentSuccess[wire.PollResult](t, a.cli(t, "/poll", agentJSON(t, poll))); got.Task != nil || got.ServerTime.IsZero() {
		t.Fatal("invalid heartbeat")
	}
	pageBody := agentJSON(t, page)
	pageBody = append(pageBody, bytes.Repeat([]byte{' '}, (256<<10)-len(pageBody))...)
	if report := agentSuccess[wire.ReportResult](t, a.cli(t, "/report", pageBody)); !report.Committed {
		t.Fatal("catalog not committed")
	}
	machines := agentSuccess[wire.MachineList](t, a.web(t, "/machine/list", nil)).Machines
	if len(machines) != 1 || len(machines[0].Harnesses) == 0 || machines[0].MachineID != register.MachineID {
		t.Fatal("missing machine")
	}
	query := "?machineId=" + register.MachineID + "&harness=codex"
	catalogPath := "/catalog" + query + "&part=0&catalogId=" + machines[0].Harnesses[0].CatalogID
	catalog := agentSuccess[wire.CatalogPage](t, a.web(t, catalogPath, nil))
	if len(catalog.Sessions) != 1 || catalog.Sessions[0].Title != page.Sessions[0].Title {
		t.Fatal("missing session")
	}
	session := page.Sessions[0]
	latest := "/task/latest" + query + "&workspaceId=" + session.WorkspaceID + "&sessionId=" + session.SessionID
	empty := agentBody(t, a.web(t, latest, nil))
	if !bytes.Contains(empty, []byte(`"task":null`)) {
		t.Fatal("expected null latest")
	}
	task := wire.TaskInput{
		TaskID: events.TaskID, Action: "send", MachineID: register.MachineID, Harness: "codex", WorkspaceID: session.WorkspaceID,
		SessionID: session.SessionID, Text: events.Events[1].Text,
	}
	result := agentSuccess[wire.TaskResult](t, a.web(t, "/task", agentJSON(t, task)))
	if result.Task == nil || result.Task.State != "queued" {
		t.Fatal("submit did not queue")
	}
	stream := "/task/stream?id=" + events.TaskID
	detail := "/task?id=" + events.TaskID
	t.Run("管理员也不能读取其他用户", func(t *testing.T) {
		admin := agentJWT(t, 2, time.Hour)
		for _, path := range []string{stream, detail, latest, catalogPath} {
			agentRejected(t, a.request(t, webAgentPath+path, admin, "", nil), 200, 10003)
		}
		agentRejected(t, a.request(t, webAgentPath+"/task", admin, "", agentJSON(t, task)), 200, 10003)
	})
	poll.PollID, poll.Capacity = uuid.NewString(), 1
	got := agentSuccess[wire.PollResult](t, a.cli(t, "/poll", agentJSON(t, poll)))
	if got.Task == nil || *got.Task != task {
		t.Fatal("delivery changed")
	}
	batch := events
	batch.Events = events.Events[:3]
	if ack := agentSuccess[wire.EventResult](t, a.cli(t, "/event", agentJSON(t, batch))); ack.AckSeq != 3 {
		t.Fatal("missing initial ack")
	}
	for _, offset := range []string{"-1", "4"} {
		agentRejected(t, a.web(t, stream+"&after="+offset, nil), 200, 10006)
	}
	t.Run("实例排空即关读者且不影响另一实例的任务", func(t *testing.T) {
		reader := newAgentHTTP(t, client)
		resp := reader.web(t, stream, nil)
		body := bufio.NewReader(resp.Body)
		if _, err := body.Peek(1); err != nil {
			t.Fatal(err)
		}
		resp.Body = body
		reader.tracker.BeginDrain()
		for _, path := range []string{
			webAgentPath + "/task", cliAgentPath + "/event", "/API/WEB/V1/AGENT/TASK/",
			"/api//cli/v1/./%61gent/event", "/api/web/v1/other/../agent/task",
		} {
			rejected := reader.request(t, path+"?model=secret-query", reader.jwt, "", invalid)
			agentRejected(t, rejected, http.StatusServiceUnavailable, 10000)
		}
		// 同前缀的其他资源仍保留原有参数采集策略。
		for _, path := range []string{"/api/web/v1/agentx/task", "/api/cli/v1/model/list"} {
			other := reader.request(t, path+"?model=ordinary-query", reader.jwt, "", nil)
			if other.StatusCode != http.StatusServiceUnavailable || other.Header.Get("Cache-Control") == "no-store" {
				t.Fatalf("unrelated request changed: %s", path)
			}
		}
		ordinary := logs.Filter(func(entry observer.LoggedEntry) bool {
			return bytes.Contains(agentJSON(t, entry.ContextMap()), []byte("ordinary-query"))
		})
		if ordinary.Len() != 2 {
			t.Fatal("missing ordinary query in access logs")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if !reader.tracker.Drain(ctx, time.Minute, time.Second) {
			t.Error("reader waited for upstream cancellation instead of initial drain")
		}
		agentStream(t, resp, task.TaskID, 1, 2, 3)
		if status := agentSuccess[wire.TaskResult](t, a.web(t, detail, nil)); status.Task == nil || status.Task.State != "running" {
			t.Fatal("drain stopped the task")
		}
	})
	t.Run("实时首包、JWT到期与断点重连", func(t *testing.T) {
		before := time.Now()
		short := agentJWT(t, 1, 3*time.Second)
		resp := a.request(t, webAgentPath+stream, short, "", nil)
		first := agentStream(t, resp, task.TaskID, 1, 2, 3)
		if first.Sub(before) >= 2*time.Second {
			t.Fatal("first chunk buffered")
		}
		if time.Since(before) < 2*time.Second {
			t.Fatal("stream closed before JWT expired")
		}
		agentRejected(t, a.request(t, webAgentPath+stream, short, "", nil), 200, 10001)
		if status := agentSuccess[wire.TaskResult](t, a.web(t, detail, nil)); status.Task == nil || status.Task.State != "running" {
			t.Fatal("closing stream stopped the task")
		}
		// 到达当前末尾时先完成握手。后两条事件由 CLI 在此之后写入。
		follow := a.web(t, stream+"&after=3", nil)
		batch.Events = events.Events[3:]
		if ack := agentSuccess[wire.EventResult](t, a.cli(t, "/event", agentJSON(t, batch))); ack.AckSeq != 5 {
			t.Fatal("missing terminal ack")
		}
		agentStream(t, follow, task.TaskID, 4, 5)
		agentStream(t, a.web(t, stream+"&after=3", nil), task.TaskID, 4, 5)
		agentStream(t, a.web(t, stream+"&after=5", nil), task.TaskID)
		if status := agentSuccess[wire.TaskResult](t, a.web(t, latest, nil)); status.Task == nil || status.Task.LastSeq != 5 {
			t.Fatal("latest task not visible")
		}
	})
	if offline := agentSuccess[wire.OfflineResult](t, a.cli(t, "/offline", agentJSON(t, wire.OfflineInput{BootID: page.BootID}))); !offline.Offline {
		t.Fatal("offline failed")
	}
	t.Run("下线后只返回机器身份，已知内容接口仍按所有者鉴权", func(t *testing.T) {
		list := agentSuccess[wire.MachineList](t, a.web(t, "/machine/list", nil))
		if len(list.Machines) != 1 || list.Machines[0].MachineID != register.MachineID {
			t.Fatal("离线机器身份丢失")
		}
		m := list.Machines[0]
		if m.Online || m.LastSeenAt.IsZero() || m.Harnesses == nil || m.ActiveTasks == nil ||
			len(m.Harnesses)+len(m.ActiveTasks) != 0 {
			t.Error("离线机器应只保留身份和最后在线时间", m)
		}
		admin := agentJWT(t, 2, time.Hour)
		for _, path := range []string{catalogPath, detail, latest, stream} {
			agentRejected(t, a.web(t, path, nil), http.StatusOK, 10009)
			agentRejected(t, a.request(t, webAgentPath+path, admin, "", nil), http.StatusOK, 10003)
		}
		agentRejected(t, a.web(t, "/task", agentJSON(t, task)), http.StatusOK, 10009)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if !a.tracker.Drain(ctx, 0, time.Second) {
		t.Fatal("reader leaked")
	}
	var captured bytes.Buffer
	for _, e := range logs.All() {
		captured.WriteString(e.Message)
		captured.Write(agentJSON(t, e.ContextMap()))
	}
	for _, secret := range []string{agentOwnerKey, a.jwt, a.device, page.Workspaces[0].Path, session.Title, task.Text, events.Events[2].Text, "secret-"} {
		if strings.Contains(captured.String(), secret) {
			t.Fatal("sensitive input logged")
		}
	}
	for _, field := range []string{"dispatchMs", "queueDepth", "replayCount"} {
		if !strings.Contains(captured.String(), field) {
			t.Errorf("missing telemetry %s", field)
		}
	}
}
