// Package config provides the configuration
package config

import (
	"encoding/hex"
	"strings"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/samber/lo"
	"github.com/spf13/viper"
)

var (
	// Env string 环境
	Env enum.Env

	// ReadTimeout time Fiber读取超时时间
	ReadTimeout time.Duration

	// WriteTimeout time Fiber写入超时时间
	WriteTimeout time.Duration

	// LogLevel string 日志级别
	LogLevel string

	// LogDirPath string 日志目录路径
	LogDirPath string

	// Oauth2GithubClientID string Github OAuth2 Client ID
	Oauth2GithubClientID string

	// Oauth2GithubClientSecret string Github OAuth2 Client Secret
	Oauth2GithubClientSecret string

	// Oauth2GithubRedirectURL string Github OAuth2 Redirect URL
	Oauth2GithubRedirectURL string

	// Oauth2GoogleClientID string Google OAuth2 Client ID
	Oauth2GoogleClientID string

	// Oauth2GoogleClientSecret string Google OAuth2 Client Secret
	Oauth2GoogleClientSecret string

	// Oauth2GoogleRedirectURL string Google OAuth2 Redirect URL
	Oauth2GoogleRedirectURL string

	// PostgresUser string Postgres用户名
	PostgresUser string

	// PostgresPassword string Postgres密码
	PostgresPassword string

	// PostgresHost string Postgres主机
	PostgresHost string

	// PostgresPort string Postgres端口
	PostgresPort string

	// PostgresDatabase string Postgres数据库
	PostgresDatabase string

	// PostgresSSLMode string Postgres SSL模式
	PostgresSSLMode string

	// RedisHost string Redis主机
	RedisHost string

	// RedisPort string Redis端口
	RedisPort string

	// RedisPassword string Redis密码
	RedisPassword string

	// ObjectStorageEndpoint string 消息图片 S3 兼容对象存储 endpoint（可带 http/https 前缀），留空则不上传
	ObjectStorageEndpoint string

	// ObjectStorageBucket string 消息图片对象存储 bucket
	ObjectStorageBucket string

	// ObjectStorageRegion string 消息图片对象存储 region
	ObjectStorageRegion string

	// ObjectStorageAccessKey string 消息图片对象存储 access key
	ObjectStorageAccessKey string

	// ObjectStorageSecretKey string 消息图片对象存储 secret key
	ObjectStorageSecretKey string

	// ObjectStorageTLS bool endpoint 不带协议前缀时是否使用 https
	ObjectStorageTLS bool

	// ObjectStoragePathStyle bool 是否使用 path-style 访问（MinIO 等需要）
	ObjectStoragePathStyle bool

	// JwtAccessTokenExpired time.Duration Access Jwt Token过期时间
	JwtAccessTokenExpired time.Duration

	// JwtAccessTokenSecret string Jwt Access Token密钥
	JwtAccessTokenSecret string

	// JwtRefreshTokenExpired time.Duration Refresh Jwt Token过期时间
	JwtRefreshTokenExpired time.Duration

	// JwtRefreshTokenSecret string Jwt Refresh Token密钥
	JwtRefreshTokenSecret string

	// SQLBatchSize int SQL批量操作大小
	SQLBatchSize int

	// TrustedProxies []string 可信代理IP列表
	TrustedProxies []string

	// GuardAllowIPs []string 路由扫描防护白名单 IP 列表
	GuardAllowIPs []string

	// CLSEndpoint string 腾讯云 CLS Endpoint
	CLSEndpoint string

	// CLSSecretID string 腾讯云 CLS Secret ID
	CLSSecretID string

	// CLSSecretKey string 腾讯云 CLS Secret Key
	CLSSecretKey string

	// CLSTopicID string 腾讯云 CLS 日志主题 ID
	CLSTopicID string

	// CLSLevel string 腾讯云 CLS 日志级别
	CLSLevel string

	// CronSessionTerminalCleanupEnabled bool 是否启用 Session 终态清理定时任务
	CronSessionTerminalCleanupEnabled bool

	// CronBlobUploadRetryEnabled bool 是否启用消息图片补传定时任务
	CronBlobUploadRetryEnabled bool

	// CronSoftDeletePurgeEnabled bool 是否启用软删除清理定时任务
	CronSoftDeletePurgeEnabled bool

	// CronThinkExtractEnabled bool 是否启用 Think 内容提取定时任务
	CronThinkExtractEnabled bool

	// CronOAuthMaintenanceEnabled bool 是否启用订阅账号维护定时任务（临期 token 刷新 + 额度探测）
	CronOAuthMaintenanceEnabled bool

	// CronModelHealthProbeEnabled bool 是否启用模型不可用证据复验定时任务
	CronModelHealthProbeEnabled bool

	// UpstreamRetryMaxAttempts int 上游请求重试最大次数（不含首次请求）
	UpstreamRetryMaxAttempts int

	// UpstreamRetryInitialBackoff time.Duration 上游请求重试初始退避时间
	UpstreamRetryInitialBackoff time.Duration

	// UpstreamRetryMaxBackoff time.Duration 上游请求重试最大退避时间
	UpstreamRetryMaxBackoff time.Duration

	// UpstreamRetryJitterFactor float64 上游请求重试退避抖动因子 (0~1)
	UpstreamRetryJitterFactor float64

	// UpstreamGzipRequestURLs []string 上游请求体使用 gzip 压缩的完整 HTTPS 目标地址清单
	//
	// 逗号分隔、默认空（关闭）。启动时由 transport.InitRequestCompression 解析校验：
	// 非 HTTPS、通配、凭据、查询串、片段、同一 URL 双重编码都会中止启动。
	UpstreamGzipRequestURLs []string

	// UpstreamZstdRequestURLs []string 上游请求体使用 zstd 压缩的完整 HTTPS 目标地址清单
	//
	// 与 UpstreamGzipRequestURLs 同规则；两个清单出现同一规范化 URL 视为配置错误。
	UpstreamZstdRequestURLs []string

	// MockUpstreamEnabled bool 是否启用 mock 上游（压测用）
	//	开启后 Model 表 upstream_model = mock-llm 的请求改由进程内随机流生成，
	//	不向上游发起 HTTP；默认关闭，避免生产误配后拿到假响应。
	MockUpstreamEnabled bool

	// OAuthCredentialKey []byte 订阅账号 OAuth 凭据加密密钥（AES-256-GCM）
	//	hex 64 字符（openssl rand -hex 32）；空或非法时 OAuth 凭据读写 fail-closed
	//	（不影响 API Key 端点）。密钥丢失 = 已绑定订阅账号需全部重新授权。
	OAuthCredentialKey []byte

	// OAuthSubscriptionProxy 是 Codex、Claude 订阅流量共用的出站代理配置。
	OAuthSubscriptionProxy string

	// UpstreamCircuitEnabled bool 是否启用上游熔断
	UpstreamCircuitEnabled bool

	// UpstreamCircuitWindow time.Duration 熔断滑动窗口时长
	UpstreamCircuitWindow time.Duration

	// UpstreamCircuitMinRequests int 窗口内最少请求数（低于该值不熔断）
	UpstreamCircuitMinRequests int

	// UpstreamCircuitErrorThreshold float64 熔断错误率阈值 (0~1)
	UpstreamCircuitErrorThreshold float64

	// UpstreamCircuitOpenTimeout time.Duration 熔断打开保持时长
	UpstreamCircuitOpenTimeout time.Duration

	// UpstreamCircuitHalfOpenMaxRequests int 半开期并发探测请求数
	UpstreamCircuitHalfOpenMaxRequests int

	// UpstreamBulkheadEnabled bool 是否启用每上游并发隔离
	UpstreamBulkheadEnabled bool

	// UpstreamBulkheadMaxConcurrent int 每上游最大并发转发数
	UpstreamBulkheadMaxConcurrent int

	// UpstreamBulkheadAcquireTimeout time.Duration 获取信号量等待超时
	UpstreamBulkheadAcquireTimeout time.Duration

	// UpstreamOAuthMaxConcurrent int 每个订阅账号在单个 Pod 上的最大在途请求数
	UpstreamOAuthMaxConcurrent int

	// UpstreamOAuthQueueTimeout time.Duration 订阅账号满载时的最长排队时间
	UpstreamOAuthQueueTimeout time.Duration

	// HTTPClientTimeout time.Duration 上游 HTTP 客户端总超时时间（含响应 body 读取）
	HTTPClientTimeout time.Duration

	// HTTPBodyLimit int fiber 层全局请求体上限（BodyLimit，字节），HTTP_BODY_LIMIT 环境变量可覆盖
	HTTPBodyLimit int

	// GatewaySharedPoolFallback bool 网关模型解析共享池回退开关
	//
	// 开启后：用户名下解析不到 alias 时，回退查共享池（user_id=0 的存量/共享配置）。
	// 用于用户级多租户化（PR #162）上线后的平滑过渡，避免存量用户 LLM 调用即刻中断。
	GatewaySharedPoolFallback bool

	// GatewayAutoCacheControl bool 翻译到 Anthropic 时自动注入顶层缓存断点
	//
	// 仅作用于 Chat/Responses → Anthropic 的翻译路径；原生 Anthropic 请求不动。
	// 客户端已带缓存标记或前缀过短时跳过。默认关闭。
	GatewayAutoCacheControl bool
)

// PoolGroupConfig 协程池分组配置
type PoolGroupConfig struct {
	Workers   int
	QueueSize int
}

// PoolConfig 协程池配置
type PoolConfig struct {
	Store PoolGroupConfig
	Agent PoolGroupConfig
	// Blob 消息图片压缩与上传池（与 Store 池隔离，避免拖慢消息与审计落库）
	Blob PoolGroupConfig
}

// Pool Store 池和 Agent 池的全局配置
var Pool PoolConfig

func init() {
	InitEnvironment()
}

// parseOAuthCredentialKey 解析 hex 编码的凭据加密密钥。
//
// 空串或非法值（非 hex / 长度不为 32 字节）返回 nil：OAuth 凭据读写路径据此
// fail-closed，绝不在密钥异常时降级为明文存储。
func parseOAuthCredentialKey(raw string) []byte {
	key, err := hex.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(key) != constant.SecretBoxKeyLength {
		return nil
	}
	return key
}

// InitEnvironment 从环境变量重新加载配置（包 init 时自动调用；测试中可重复调用以验证环境变量覆盖）。
func InitEnvironment() {
	config := viper.New()
	config.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	config.SetDefault("env", enum.EnvProduction)

	config.SetDefault("read.timeout", 10*time.Second)
	config.SetDefault("write.timeout", 5*time.Minute)
	config.SetDefault("http.client.timeout", constant.HTTPClientTimeout)
	config.SetDefault("http.body.limit", constant.MaxHTTPBodyBytes)

	config.SetDefault("log.level", "info")
	config.SetDefault("log.dir", "./logs")

	config.SetDefault("pool.store.workers", 50)
	config.SetDefault("pool.store.queue_size", 1000)
	config.SetDefault("pool.agent.workers", 10)
	config.SetDefault("pool.agent.queue_size", 100)
	config.SetDefault("pool.blob.workers", 2)
	config.SetDefault("pool.blob.queue_size", 200)

	config.SetDefault("sql.batch.size", 500)

	config.SetDefault("postgres.sslmode", "disable")

	// 172.18.0.1 为 Docker 网桥默认网关；10.42.0.0/16 为 k3s 默认 pod CIDR，
	// 生产 LoadBalancer 的 svclb 会把源 IP SNAT 成该网段的 pod IP，必须信任才能取到 XFF。
	config.SetDefault("trusted.proxies", "172.18.0.1,10.42.0.0/16")
	config.SetDefault("cron.session.terminal_cleanup.enabled", true)
	config.SetDefault("cron.soft.delete.purge.enabled", true)
	config.SetDefault("cron.oauth.maintenance.enabled", true)
	config.SetDefault("cron.model.health_probe.enabled", true)
	config.SetDefault("cron.blob.upload_retry.enabled", true)

	config.SetDefault("upstream.retry.max_attempts", 5)
	config.SetDefault("upstream.retry.initial_backoff", 500*time.Millisecond)
	config.SetDefault("upstream.retry.max_backoff", 2*time.Second)
	config.SetDefault("upstream.retry.jitter_factor", 0.3)

	config.SetDefault("upstream.gzip.request.urls", "")
	config.SetDefault("upstream.zstd.request.urls", "")

	config.SetDefault("mock.upstream.enabled", false)

	config.SetDefault("oauth.credential_key", "")

	config.SetDefault("upstream.circuit.enabled", true)
	config.SetDefault("upstream.circuit.window", 60*time.Second)
	config.SetDefault("upstream.circuit.min_requests", 10)
	config.SetDefault("upstream.circuit.error_threshold", 0.5)
	config.SetDefault("upstream.circuit.open_timeout", 30*time.Second)
	config.SetDefault("upstream.circuit.halfopen_max_requests", 1)
	config.SetDefault("upstream.bulkhead.enabled", true)
	config.SetDefault("upstream.bulkhead.max_concurrent", 32)
	config.SetDefault("upstream.bulkhead.acquire_timeout", time.Second)
	config.SetDefault("upstream.oauth.max_concurrent", 2)
	config.SetDefault("upstream.oauth.queue_timeout", 30*time.Second)

	config.SetDefault("gateway.shared_pool_fallback", false)
	config.SetDefault("gateway.auto_cache_control", false)

	config.SetDefault("object.storage.region", "auto")
	config.SetDefault("object.storage.tls", true)
	config.SetDefault("object.storage.path.style", false)

	config.AutomaticEnv()

	Env = config.GetString("env")

	ReadTimeout = config.GetDuration("read.timeout")
	WriteTimeout = config.GetDuration("write.timeout")

	HTTPClientTimeout = config.GetDuration("http.client.timeout")
	// ≤0/非数字（GetInt 得 0）回落默认值，而非 fiber 的 4MB 内建默认；下限钳到管理路由 1MB，防误配过小
	HTTPBodyLimit = config.GetInt("http.body.limit")
	if HTTPBodyLimit <= 0 {
		HTTPBodyLimit = constant.MaxHTTPBodyBytes
	}
	HTTPBodyLimit = max(HTTPBodyLimit, constant.MinHTTPBodyBytes)

	LogLevel = config.GetString("log.level")
	LogDirPath = config.GetString("log.dir")

	Oauth2GithubClientID = config.GetString("oauth2.github.client.id")
	Oauth2GithubClientSecret = config.GetString("oauth2.github.client.secret")
	Oauth2GithubRedirectURL = config.GetString("oauth2.github.redirect.url")

	Oauth2GoogleClientID = config.GetString("oauth2.google.client.id")
	Oauth2GoogleClientSecret = config.GetString("oauth2.google.client.secret")
	Oauth2GoogleRedirectURL = config.GetString("oauth2.google.redirect.url")

	PostgresUser = config.GetString("postgres.user")
	PostgresPassword = config.GetString("postgres.password")
	PostgresHost = config.GetString("postgres.host")
	PostgresPort = config.GetString("postgres.port")
	PostgresDatabase = config.GetString("postgres.database")
	PostgresSSLMode = config.GetString("postgres.sslmode")

	RedisHost = config.GetString("redis.host")
	RedisPort = config.GetString("redis.port")
	RedisPassword = config.GetString("redis.password")

	ObjectStorageEndpoint = config.GetString("object.storage.endpoint")
	ObjectStorageBucket = config.GetString("object.storage.bucket")
	ObjectStorageRegion = config.GetString("object.storage.region")
	ObjectStorageAccessKey = config.GetString("object.storage.access.key")
	ObjectStorageSecretKey = config.GetString("object.storage.secret.key")
	ObjectStorageTLS = config.GetBool("object.storage.tls")
	ObjectStoragePathStyle = config.GetBool("object.storage.path.style")

	JwtAccessTokenExpired = config.GetDuration("jwt.access.token.expired")
	JwtAccessTokenSecret = config.GetString("jwt.access.token.secret")

	JwtRefreshTokenExpired = config.GetDuration("jwt.refresh.token.expired")
	JwtRefreshTokenSecret = config.GetString("jwt.refresh.token.secret")

	SQLBatchSize = config.GetInt("sql.batch.size")

	CLSEndpoint = config.GetString("cls.endpoint")
	CLSSecretID = config.GetString("cls.secret.id")
	CLSSecretKey = config.GetString("cls.secret.key")
	CLSTopicID = config.GetString("cls.topic.id")
	CLSLevel = config.GetString("cls.level")

	CronSessionTerminalCleanupEnabled = config.GetBool("cron.session.terminal_cleanup.enabled")
	CronBlobUploadRetryEnabled = config.GetBool("cron.blob.upload_retry.enabled")
	CronSoftDeletePurgeEnabled = config.GetBool("cron.soft.delete.purge.enabled")
	CronThinkExtractEnabled = config.GetBool("cron.think.extract.enabled")
	CronOAuthMaintenanceEnabled = config.GetBool("cron.oauth.maintenance.enabled")
	CronModelHealthProbeEnabled = config.GetBool("cron.model.health_probe.enabled")

	UpstreamRetryMaxAttempts = config.GetInt("upstream.retry.max_attempts")
	UpstreamRetryInitialBackoff = config.GetDuration("upstream.retry.initial_backoff")
	UpstreamRetryMaxBackoff = config.GetDuration("upstream.retry.max_backoff")
	UpstreamRetryJitterFactor = config.GetFloat64("upstream.retry.jitter_factor")

	UpstreamGzipRequestURLs = splitConfigList(config.GetString("upstream.gzip.request.urls"))
	UpstreamZstdRequestURLs = splitConfigList(config.GetString("upstream.zstd.request.urls"))

	MockUpstreamEnabled = config.GetBool("mock.upstream.enabled")

	OAuthCredentialKey = parseOAuthCredentialKey(config.GetString("oauth.credential_key"))
	OAuthSubscriptionProxy = config.GetString("oauth.subscription.proxy")

	UpstreamCircuitEnabled = config.GetBool("upstream.circuit.enabled")
	UpstreamCircuitWindow = max(config.GetDuration("upstream.circuit.window"), constant.ResilienceMinWindow)
	// 极端配置（0/负值/越界）会让组件行为静默退化（单次失败即熔断、熔断永不
	// 触发、Open 立即半开、bulkhead 全拒等），统一在读取处钳制到合法区间。
	UpstreamCircuitMinRequests = max(config.GetInt("upstream.circuit.min_requests"), constant.ResilienceMinMinRequests)
	UpstreamCircuitErrorThreshold = min(max(config.GetFloat64("upstream.circuit.error_threshold"), constant.ResilienceMinErrorThreshold), constant.ResilienceMaxErrorThreshold)
	UpstreamCircuitOpenTimeout = max(config.GetDuration("upstream.circuit.open_timeout"), constant.ResilienceMinOpenTimeout)
	UpstreamCircuitHalfOpenMaxRequests = max(config.GetInt("upstream.circuit.halfopen_max_requests"), constant.ResilienceMinHalfOpenMaxRequests)
	UpstreamBulkheadEnabled = config.GetBool("upstream.bulkhead.enabled")
	UpstreamBulkheadMaxConcurrent = max(config.GetInt("upstream.bulkhead.max_concurrent"), constant.ResilienceMinMaxConcurrent)
	UpstreamBulkheadAcquireTimeout = max(config.GetDuration("upstream.bulkhead.acquire_timeout"), constant.ResilienceMinAcquireTimeout)
	UpstreamOAuthMaxConcurrent = max(config.GetInt("upstream.oauth.max_concurrent"), constant.ResilienceMinMaxConcurrent)
	UpstreamOAuthQueueTimeout = max(config.GetDuration("upstream.oauth.queue_timeout"), constant.ResilienceMinAcquireTimeout)

	GatewaySharedPoolFallback = config.GetBool("gateway.shared_pool_fallback")
	GatewayAutoCacheControl = config.GetBool("gateway.auto_cache_control")

	Pool = PoolConfig{
		Store: PoolGroupConfig{
			Workers:   config.GetInt("pool.store.workers"),
			QueueSize: config.GetInt("pool.store.queue_size"),
		},
		Agent: PoolGroupConfig{
			Workers:   config.GetInt("pool.agent.workers"),
			QueueSize: config.GetInt("pool.agent.queue_size"),
		},
		Blob: PoolGroupConfig{
			Workers:   config.GetInt("pool.blob.workers"),
			QueueSize: config.GetInt("pool.blob.queue_size"),
		},
	}

	if raw := config.GetString("trusted.proxies"); raw != "" {
		TrustedProxies = lo.FilterMap(strings.Split(raw, ","), func(p string, _ int) (string, bool) {
			trimmed := strings.TrimSpace(p)
			return trimmed, trimmed != ""
		})
	}

	if raw := config.GetString("guard.allow_ips"); raw != "" {
		GuardAllowIPs = lo.FilterMap(strings.Split(raw, ","), func(p string, _ int) (string, bool) {
			trimmed := strings.TrimSpace(p)
			return trimmed, trimmed != ""
		})
	}
}

// splitConfigList 把逗号分隔的配置值解析为去空白、去空项、去重（保留首次顺序）的切片。
// 空串返回 nil；是否合法（如 HTTPS 目标）由使用方在启动时校验。
func splitConfigList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	items := lo.FilterMap(strings.Split(raw, ","), func(p string, _ int) (string, bool) {
		trimmed := strings.TrimSpace(p)
		return trimmed, trimmed != ""
	})
	return lo.Uniq(items)
}
