package modules

import (
	"context"

	"github.com/gofiber/fiber/v3"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	modelport "github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/domain/blob"
	"github.com/hcd233/aris-mass/internal/infrastructure/blobstore"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/database"
	"github.com/hcd233/aris-mass/internal/infrastructure/httpclient"
	"github.com/hcd233/aris-mass/internal/infrastructure/metrics"
	"github.com/hcd233/aris-mass/internal/infrastructure/modelsdev"
	"github.com/hcd233/aris-mass/internal/infrastructure/objectstore"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"gorm.io/gorm"
)

var InfraModule = fx.Module(constant.DigNameInfraModule,
	fx.Provide(
		database.InitDatabase,
		cache.InitCache,
		cache.NewReadCache,
		NewObjectStore,
		NewBlobExternalizer,
		blobstore.NewReader,
		pool.NewPoolManager,
		inflight.NewTracker,
		metrics.NewRegistry,
		metrics.NewSSEGauge,
		fx.Annotate(
			metrics.NewTokenUsageCounter,
			fx.As(new(usecase.TokenUsageRecorder)),
			fx.As(fx.Self()),
		),
		metrics.NewHTTPCollector,
		NewMetricsMiddleware,
		cache.NewRuntimeMetricsCache,
		NewMetricsFlusher,
		NewModelsDevClient,
		NewModelSpecProvider,
	),
	// 请求体压缩策略在启动时解析校验：非法目标地址或 gzip/zstd 双重配置会中止启动。
	fx.Invoke(InitHTTPClient, transport.InitRequestCompression),
)

// NewModelsDevClient 构造 models.dev 公开规格客户端（复用通用 HTTP 客户端与 Redis 缓存）
func NewModelsDevClient(cache *redis.Client) *modelsdev.Client {
	return modelsdev.NewClient(httpclient.GetHTTPClient(), cache)
}

// NewModelSpecProvider 绑定公开模型规格来源端口到 modelsdev 客户端
func NewModelSpecProvider(client *modelsdev.Client) modelport.ModelSpecProvider {
	return client
}

// NewObjectStore 消息图片对象存储（进程内单例，与 cron、CLI 共用）；未配置时为 nil（图片暂存 blobs 表）
func NewObjectStore() blob.ObjectStore {
	return objectstore.Default()
}

// NewBlobExternalizer 消息图片外置器；压缩与上传在独立协程池中执行，随 PoolManager 一起停止
func NewBlobExternalizer(db *gorm.DB, store blob.ObjectStore) *blobstore.Externalizer {
	uploader := blobstore.NewAsyncUploader(db, store, config.Pool.Blob.Workers, config.Pool.Blob.QueueSize)
	return blobstore.NewExternalizer(db, uploader)
}

func InitHTTPClient(lifecycle fx.Lifecycle) error {
	httpclient.InitHTTPClient()
	if config.OAuthSubscriptionProxy == "" {
		return nil
	}
	// InfraModule 的 Invoke 先于 cron 装配，避免维护任务在代理就绪前直连。
	stopProxy, err := httpclient.InitSubscriptionProxy(config.OAuthSubscriptionProxy)
	if err != nil {
		return err
	}
	lifecycle.Append(fx.Hook{
		OnStop: func(context.Context) error {
			return stopProxy()
		},
	})
	return nil
}

func NewMetricsMiddleware(collector *metrics.HTTPCollector) fiber.Handler {
	return collector.Middleware()
}

func NewMetricsFlusher(registry *prometheus.Registry, store *cache.RuntimeMetricsCache) *metrics.Flusher {
	return metrics.NewFlusher(registry, store, constant.RuntimeMetricsFlushInterval, constant.RuntimeMetricsRetention)
}
