package modules

import (
	"github.com/hcd233/aris-mass/internal/application/llmproxy/oauthquota"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/inflight"
	"github.com/hcd233/aris-mass/internal/config"
	apikeyservice "github.com/hcd233/aris-mass/internal/domain/apikey/service"
	identityservice "github.com/hcd233/aris-mass/internal/domain/identity/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	llmproxyservice "github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	oauthsvc "github.com/hcd233/aris-mass/internal/domain/oauth2/service"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/jwt"
	infraoauth "github.com/hcd233/aris-mass/internal/infrastructure/oauth2"
	"github.com/hcd233/aris-mass/internal/infrastructure/oauthprovider"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/hcd233/aris-mass/internal/infrastructure/transport"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
)

var RepositoryModule = fx.Module(constant.DigNameRepositoryModule,
	fx.Provide(
		repository.NewUserRepository,
		repository.NewAPIKeyRepository,
		repository.NewSessionReadRepository,
		repository.NewSessionRepository,
		repository.NewAuditRepository,
		repository.NewDashboardRepository,
		repository.NewDemoConfigRepository,
		repository.NewDemoSessionRepository,
		repository.NewCachedEndpointRepository,
		repository.NewCachedModelRepository,
		repository.NewCachedEndpointReadRepository,
		repository.NewOAuthEndpointRepository,
		repository.NewOAuthCredentialRepository,
		cache.NewOAuthFlowCache,
		NewOAuthAccessCache,
		oauthprovider.NewClients,
		oauthprovider.NewDefaultTokenProvider,
		cache.NewShareCache,
		fx.Annotate(
			cache.NewShareCache,
			fx.As(new(sessionport.ShareCreator)),
		),
		cache.NewSessionDetailCache,
		transport.NewEndpointGuard,
		NewOpenAIProxy,
		NewAnthropicProxy,
		apikeyservice.NewAPIKeyGenerator,
		NewOauth2Platforms,
		NewStateManager,
		NewTaskSubmitter,
		cache.NewEndpointAffinityCache,
		cache.NewEndpointSinkCache,
		NewQuotaRecorder,
		NewEndpointResolver,
		repository.NewTriggerRepository,
		cache.NewTriggerHitCache,
		repository.NewCronRepository,
		repository.NewCronCallAuditRepository,
		repository.NewDemoAccessAuditRepository,
		repository.NewAgentHarnessRuleRepository,
		fx.Annotate(
			NewAccessTokenSignerImpl,
			fx.ResultTags(`name:"accessSigner"`),
		),
		fx.Annotate(
			NewRefreshTokenSignerImpl,
			fx.ResultTags(`name:"refreshSigner"`),
		),
	),
)

// NewOAuthAccessCache 订阅账号 access token 缓存（Redis，token 以同一把凭据密钥加密）
func NewOAuthAccessCache(redisClient *redis.Client) llmproxyservice.OAuthAccessCache {
	return cache.NewOAuthAccessCache(redisClient, config.OAuthCredentialKey)
}

// NewOpenAIProxy 装配 OpenAI 上游代理：外层 mock 装饰器按开关与标记决定本地生成，
// 内层为真实 HTTP 代理。装饰器默认不生效（config.MockUpstreamEnabled=false）。
func NewOpenAIProxy(tracker *inflight.Tracker, guard *transport.EndpointGuard) usecase.OpenAIProxyPort {
	return transport.NewMockOpenAIProxy(transport.NewOpenAIProxy(tracker, guard))
}

// NewAnthropicProxy 同 NewOpenAIProxy，覆盖 Anthropic 协议。
func NewAnthropicProxy(tracker *inflight.Tracker, guard *transport.EndpointGuard) usecase.AnthropicProxyPort {
	return transport.NewMockAnthropicProxy(transport.NewAnthropicProxy(tracker, guard))
}

func NewOauth2Platforms() map[string]oauthsvc.Platform {
	return map[string]oauthsvc.Platform{
		enum.Oauth2PlatformGithub: infraoauth.NewGithubPlatform(),
		enum.Oauth2PlatformGoogle: infraoauth.NewGooglePlatform(),
	}
}

func NewStateManager(redisClient *redis.Client) oauthsvc.StateManager {
	return infraoauth.NewRedisStateManager(redisClient)
}

func NewTaskSubmitter(pm *pool.PoolManager) usecase.TaskSubmitter {
	return pm
}

// NewEndpointResolver 装配端点解析器：订阅调度信号来自沉底缓存、EndpointGuard 的在途计数与被动额度落库器。
func NewEndpointResolver(
	endpointRepo llmproxy.EndpointRepository,
	modelRepo llmproxy.ModelRepository,
	affinity llmproxyservice.EndpointAffinity,
	sink llmproxyservice.EndpointSink,
	guard *transport.EndpointGuard,
	quotaRecorder *oauthquota.Recorder,
) llmproxyservice.EndpointResolver {
	signals := llmproxyservice.SchedulingSignals{Sink: sink, Load: guard, Quota: quotaRecorder}
	return llmproxyservice.NewEndpointResolver(endpointRepo, modelRepo, config.GatewaySharedPoolFallback, affinity, signals)
}

// NewQuotaRecorder 装配响应头被动额度落库器（写入 OAuth 凭据的额度快照）。
func NewQuotaRecorder(credRepo llmproxy.OAuthCredentialRepository) *oauthquota.Recorder {
	return oauthquota.NewRecorder(credRepo)
}

func NewAccessTokenSignerImpl() identityservice.TokenSigner {
	return jwt.NewAccessTokenSigner()
}

func NewRefreshTokenSignerImpl() identityservice.TokenSigner {
	return jwt.NewRefreshTokenSigner()
}
