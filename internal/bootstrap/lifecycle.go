package bootstrap

import (
	"context"
	"errors"
	"net"

	"github.com/gofiber/fiber/v3"
	triggerapp "github.com/hcd233/aris-mass/internal/application/trigger"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/cron"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/database"
	"github.com/hcd233/aris-mass/internal/infrastructure/metrics"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type lifecycleParams struct {
	fx.In

	Lifecycle       fx.Lifecycle
	Shutdowner      fx.Shutdowner
	App             *fiber.App
	DB              *gorm.DB
	Cache           *redis.Client
	PoolManager     *pool.PoolManager
	InflightTracker *inflight.Tracker
	MetricsFlusher  *metrics.Flusher
	CronEntries     []cron.Cron
	CronManager     *cron.CronManager
	TriggerService  *triggerapp.TriggerService
	ListenHost      string `name:"listenHost"`
	ListenPort      string `name:"listenPort"`
}

func registerLifecycleHooks(params lifecycleParams) {
	// Fx 逆序执行 OnStop。HTTP 启动钩子最后注册，绑定失败时 Fx 会回滚
	// 已启动的指标、任务池、cron 等资源，而不运行失败的 HTTP 钩子。
	params.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error { return nil },
		OnStop: func(ctx context.Context) error {
			return cache.CloseCache(params.Cache)
		},
	})

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error { return nil },
		OnStop: func(ctx context.Context) error {
			return database.CloseDatabase(params.DB)
		},
	})

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			_ = params.TriggerService.Rebuild(ctx) //nolint:errcheck // 启动失败由 syncLoop 兜底
			params.TriggerService.StartSync(ctx)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			params.TriggerService.StopSync()
			return nil
		},
	})

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error { return nil },
		OnStop: func(ctx context.Context) error {
			return logger.Logger().Sync()
		},
	})

	params.Lifecycle.Append(fx.Hook{
		OnStart: func(context.Context) error {
			params.MetricsFlusher.Start()
			return nil
		},
		OnStop: func(context.Context) error {
			params.MetricsFlusher.Stop()
			return nil
		},
	})
	params.Lifecycle.Append(fx.StopHook(func(ctx context.Context) error {
		poolCtx, cancel := context.WithTimeout(ctx, constant.PoolStopTimeout)
		defer cancel()
		return params.PoolManager.StopWithContext(poolCtx)
	}))
	// 单独注册：绑定失败时仍须停止已在构造阶段启动的 cron；正常下线则先摘流。
	var listener net.Listener
	params.Lifecycle.Append(fx.StopHook(func(ctx context.Context) error {
		params.InflightTracker.BeginDrain()
		cronCtx, cancelCron := context.WithTimeout(ctx, constant.CronStopTimeout)
		cronErr := params.CronManager.StopAll(cronCtx)
		cancelCron()
		var drainErr error
		if !params.InflightTracker.Drain(ctx, constant.InflightDrainSoftTimeout, constant.InflightDrainHardTimeout) {
			drainErr = context.DeadlineExceeded
			if ctx.Err() != nil {
				drainErr = ctx.Err()
			}
		}
		if listener == nil {
			return errors.Join(cronErr, drainErr)
		}
		shutdownCtx, cancelHTTP := context.WithTimeout(ctx, constant.FiberShutdownTimeout)
		defer cancelHTTP()
		httpErr := params.App.ShutdownWithContext(shutdownCtx)
		// 即使紧接 OnStart 就停止（Fiber 尚未接管 socket），也要释放绑定的端口。
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			httpErr = errors.Join(httpErr, err)
		}
		return errors.Join(cronErr, drainErr, httpErr)
	}))
	params.Lifecycle.Append(fx.StartHook(func(ctx context.Context) error {
		var cfg net.ListenConfig
		addr := net.JoinHostPort(params.ListenHost, params.ListenPort)
		ln, err := cfg.Listen(ctx, fiber.NetworkTCP4, addr)
		if err != nil {
			return err
		}
		listener = ln
		go func() {
			err := params.App.Listener(ln)
			if params.InflightTracker.IsDraining() {
				return
			}
			logger.Logger().Error("[Server] HTTP server exited unexpectedly", zap.Error(err))
			if err := params.Shutdowner.Shutdown(fx.ExitCode(1)); err != nil {
				logger.Logger().Error("[Server] Cannot request shutdown", zap.Error(err))
			}
		}()
		return nil
	}))
}
