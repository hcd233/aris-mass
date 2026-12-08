package bootstrap

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gofiber/fiber/v3"
	triggerapp "github.com/hcd233/aris-mass/internal/application/trigger"
	appbootstrap "github.com/hcd233/aris-mass/internal/bootstrap"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/cron"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/metrics"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"gopkg.in/yaml.v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 用进程内数据库替换生产基础设施；钩子、请求跟踪器和任务池均来自实际 Fx 图。
func newLifecycleApp(t *testing.T, port string, opts ...fx.Option) *fx.App {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Trigger{}, &model.DemoAccessAudit{}); err != nil {
		t.Fatal(err)
	}
	redisServer := miniredis.RunT(t)
	cache := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	options := []fx.Option{fx.NopLogger, fx.Replace(db, cache, []cron.Cron{}, cron.NewCronManager(cron.CronDeps{}))}
	return appbootstrap.BuildFxApp("127.0.0.1", port, append(options, opts...)...)
}

func TestHTTPStartReportsOccupiedPort(t *testing.T) { //nolint:paralleltest // Fx 应用装配会重置进程共享的 HTTP 客户端。
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	app := newLifecycleApp(t, port)
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); !errors.Is(err, syscall.EADDRINUSE) {
		if err == nil {
			_ = app.Stop(t.Context())
		}
		t.Fatalf("Start() = %v, want EADDRINUSE", err)
	}
}

type blockingCron struct{ entered, release chan struct{} }

func (c blockingCron) Start(string) error { return nil }
func (c blockingCron) Stop()              { close(c.entered); <-c.release }
func (c blockingCron) StopGracefully()    { c.Stop() }
func (c blockingCron) Trigger() bool      { return false }

func TestStopRejectsTrafficBeforeWaitingForCron(t *testing.T) { //nolint:paralleltest // Fx 应用装配会重置进程共享的 HTTP 客户端。
	blocker := blockingCron{entered: make(chan struct{}), release: make(chan struct{})}
	var tracker *inflight.Tracker
	var manager *cron.CronManager
	var pools *pool.PoolManager
	app := newLifecycleApp(t, "0", fx.Populate(&tracker, &manager, &pools))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	manager.Register("blocking", blocker, "", nil)
	if !tracker.Track() {
		t.Fatal("expected initial admission")
	}
	stopResult := make(chan error, 1)
	go func() { stopResult <- app.Stop(t.Context()) }()
	select {
	case <-blocker.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("cron was not stopped")
	}
	if !tracker.IsDraining() {
		t.Error("readiness still accepts requests while cron is stopping")
	}
	if tracker.Track() {
		tracker.Untrack()
		t.Error("new request admitted while cron is stopping")
	}
	close(blocker.release)
	if err := pools.SubmitDemoAccessAuditTask(&dto.DemoAccessAuditTask{Ctx: t.Context()}); err != nil {
		t.Errorf("pool refused inflight cleanup: %v", err)
	}
	tracker.Untrack()
	select {
	case <-stopResult:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not finish after release")
	}
}

// Fiber 在显式关闭监听器时也可能从 Serve 正常返回；未进入 Fx 下线的退出仍是故障。
func TestUnexpectedHTTPExitRequestsFxShutdown(t *testing.T) { //nolint:paralleltest // Fx 应用装配会重置进程共享的 HTTP 客户端。
	var server *fiber.App
	app := newLifecycleApp(t, "0", fx.Populate(&server))
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	addr := make(chan string, 1)
	server.Hooks().OnListen(func(d fiber.ListenData) error { addr <- net.JoinHostPort(d.Host, d.Port); return nil })
	sig := app.Wait()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := app.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Stop(t.Context()) }() // 测试 stdout 不支持日志 Sync，不属于 HTTP 退出断言。
	var host string
	select {
	case host = <-addr:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/metrics", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := server.ShutdownWithContext(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-sig:
		if s.ExitCode == 0 {
			t.Fatal("unexpected exit requested successful shutdown")
		}
	case <-ctx.Done():
		t.Fatal("Fx was not notified when HTTP exited")
	}
}

func TestStopCancellationInterruptsInflightRequests(t *testing.T) { //nolint:paralleltest // Fx 应用装配会重置进程共享的 HTTP 客户端。
	var tracker *inflight.Tracker
	var manager *cron.CronManager
	// 强制取消模拟进程退出，Fx 会跳过余下的钩子；测试进程还要回收这些真实资源。
	var flusher *metrics.Flusher
	var trigger *triggerapp.TriggerService
	var pools *pool.PoolManager
	var cache *redis.Client
	var db *gorm.DB
	app := newLifecycleApp(t, "0", fx.Populate(&tracker, &manager, &flusher, &trigger, &pools, &cache, &db))
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		flusher.Stop()
		trigger.StopSync()
		pools.Stop()
		_ = cache.Close()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}()
	blocker := blockingCron{entered: make(chan struct{}), release: make(chan struct{})}
	manager.Register("blocking", blocker, "", nil)
	if !tracker.Track() {
		t.Fatal("request not admitted")
	}
	upstream, cancelUpstream := tracker.CancelOnDrain(t.Context())
	defer cancelUpstream()
	stopCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- app.Stop(stopCtx) }()
	select {
	case <-blocker.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("cron did not enter stop")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Stop = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("Fx ignored stop cancellation")
	}
	select {
	case <-upstream.Done():
	case <-time.After(time.Second):
		t.Error("inflight request was not canceled at parent deadline")
	}
	close(blocker.release)
	tracker.Untrack()
}

func TestShutdownBudgetFitsPod(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../k8s/deployment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var deploy struct {
		Spec struct {
			Template struct {
				Spec struct {
					Grace      int64 `yaml:"terminationGracePeriodSeconds"`
					Containers []struct {
						Lifecycle struct {
							PreStop struct {
								Sleep struct {
									Seconds int64 `yaml:"seconds"`
								} `yaml:"sleep"`
							} `yaml:"preStop"`
						} `yaml:"lifecycle"`
					} `yaml:"containers"`
				} `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	if err := yaml.Unmarshal(data, &deploy); err != nil {
		t.Fatal(err)
	}
	pod := deploy.Spec.Template.Spec
	if len(pod.Containers) != 1 || pod.Containers[0].Lifecycle.PreStop.Sleep.Seconds <= 0 {
		t.Fatal("expected app container and preStop sleep")
	}
	appBudget := constant.ShutdownTimeout
	preStop := time.Duration(pod.Containers[0].Lifecycle.PreStop.Sleep.Seconds) * time.Second
	if preStop+appBudget >= time.Duration(pod.Grace)*time.Second {
		t.Errorf("Pod grace %ds must exceed preStop %s + Fx timeout %s", pod.Grace, preStop, appBudget)
	}
	phases := constant.CronStopTimeout + constant.InflightDrainSoftTimeout + constant.InflightDrainHardTimeout + constant.FiberShutdownTimeout + constant.PoolStopTimeout
	if phases >= appBudget {
		t.Errorf("phase budgets %s leave no cleanup reserve in %s", phases, appBudget)
	}
}
