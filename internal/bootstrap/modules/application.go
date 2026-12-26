package modules

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	agentquery "github.com/hcd233/aris-mass/internal/application/agentconnection/query"
	harnesscommand "github.com/hcd233/aris-mass/internal/application/agentharness/command"
	harnessquery "github.com/hcd233/aris-mass/internal/application/agentharness/query"
	apikeycommand "github.com/hcd233/aris-mass/internal/application/apikey/command"
	apikeyport "github.com/hcd233/aris-mass/internal/application/apikey/port"
	apikeyquery "github.com/hcd233/aris-mass/internal/application/apikey/query"
	auditport "github.com/hcd233/aris-mass/internal/application/audit/port"
	auditquery "github.com/hcd233/aris-mass/internal/application/audit/query"
	cronauditquery "github.com/hcd233/aris-mass/internal/application/cronaudit/query"
	cronmgmtcommand "github.com/hcd233/aris-mass/internal/application/cronmgmt/command"
	cronmgmtport "github.com/hcd233/aris-mass/internal/application/cronmgmt/port"
	cronmgmtquery "github.com/hcd233/aris-mass/internal/application/cronmgmt/query"
	datasetquery "github.com/hcd233/aris-mass/internal/application/dataset/query"
	democommand "github.com/hcd233/aris-mass/internal/application/demo/command"
	demoport "github.com/hcd233/aris-mass/internal/application/demo/port"
	demoquery "github.com/hcd233/aris-mass/internal/application/demo/query"
	demoauditquery "github.com/hcd233/aris-mass/internal/application/demoaccessaudit/query"
	endpointcommand "github.com/hcd233/aris-mass/internal/application/endpoint/command"
	endpointquery "github.com/hcd233/aris-mass/internal/application/endpoint/query"
	identitycommand "github.com/hcd233/aris-mass/internal/application/identity/command"
	identityport "github.com/hcd233/aris-mass/internal/application/identity/port"
	identityquery "github.com/hcd233/aris-mass/internal/application/identity/query"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	metricsport "github.com/hcd233/aris-mass/internal/application/metrics/port"
	metricsquery "github.com/hcd233/aris-mass/internal/application/metrics/query"
	modelcommand "github.com/hcd233/aris-mass/internal/application/model/command"
	modelport "github.com/hcd233/aris-mass/internal/application/model/port"
	modelquery "github.com/hcd233/aris-mass/internal/application/model/query"
	appoauth "github.com/hcd233/aris-mass/internal/application/oauth2/command"
	oauthport "github.com/hcd233/aris-mass/internal/application/oauth2/port"
	sessioncommand "github.com/hcd233/aris-mass/internal/application/session/command"
	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	sessionquery "github.com/hcd233/aris-mass/internal/application/session/query"
	triggerapp "github.com/hcd233/aris-mass/internal/application/trigger"
	triggercommand "github.com/hcd233/aris-mass/internal/application/trigger/command"
	triggerport "github.com/hcd233/aris-mass/internal/application/trigger/port"
	triggerquery "github.com/hcd233/aris-mass/internal/application/trigger/query"
	upstreamquery "github.com/hcd233/aris-mass/internal/application/upstream/query"
	"github.com/hcd233/aris-mass/internal/common/constant"
	cronpkg "github.com/hcd233/aris-mass/internal/cron"
	"github.com/hcd233/aris-mass/internal/domain/agentharness"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	apikeyservice "github.com/hcd233/aris-mass/internal/domain/apikey/service"
	"github.com/hcd233/aris-mass/internal/domain/identity"
	identityservice "github.com/hcd233/aris-mass/internal/domain/identity/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy"
	"github.com/hcd233/aris-mass/internal/domain/modelcall"
	oauthsvc "github.com/hcd233/aris-mass/internal/domain/oauth2/service"
	"github.com/hcd233/aris-mass/internal/domain/session"
	triggerdomain "github.com/hcd233/aris-mass/internal/domain/trigger"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/hcd233/aris-mass/internal/lock"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

var ApplicationModule = fx.Module(constant.DigNameApplicationModule,
	fx.Provide(
		agentquery.NewSubscriber,
		apikeycommand.NewUserExistenceChecker,
		NewIssueAPIKeyHandler,
		NewRevokeAPIKeyHandler,
		apikeyquery.NewListAPIKeysHandler,
		endpointcommand.NewCreateEndpointHandler,
		endpointcommand.NewUpdateEndpointHandler,
		endpointcommand.NewDeleteEndpointHandler,
		endpointcommand.NewOAuthAuthorizeHandler,
		endpointcommand.NewOAuthExchangeHandler,
		endpointcommand.NewOAuthReauthHandler,
		endpointquery.NewGetOAuthQuotaHandler,
		endpointcommand.NewOAuthProbeHandler,
		modelcommand.NewCreateModelHandler,
		modelcommand.NewUpdateModelHandler,
		modelcommand.NewDeleteModelHandler,
		NewListModelHandler,
		modelquery.NewPrefillSpecHandler,
		upstreamquery.NewListUpstreamHandler,
		NewRefreshTokensHandler,
		identitycommand.NewUpdateProfileHandler,
		identityquery.NewGetCurrentUserHandler,
		identityquery.NewListUsersHandler,
		NewApproveUserHandler,
		NewDemoteUserHandler,
		NewDeleteUserHandler,
		NewSetDemoUserHandler,
		NewRestoreDemoUserHandler,
		demoquery.NewGetDemoConfigHandler,
		demoquery.NewDemoModuleAccessor,
		demoquery.NewDemoSessionAccessor,
		demoquery.NewListDemoSessionsHandler,
		democommand.NewUpdateDemoConfigHandler,
		democommand.NewAddDemoSessionsHandler,
		democommand.NewRemoveDemoSessionsHandler,
		NewDemoAccessAuditSubmitter,
		NewDemoLoginHandler,
		democommand.NewDemoStatusHandler,
		appoauth.NewInitiateLoginHandler,
		NewHandleCallbackHandler,
		auditquery.NewListAllAuditLogsHandler,
		NewListAuditLogsByUserHandler,
		NewListAuditOptionHandler,
		auditquery.NewAuditService,
		NewDashboardService,
		cronmgmtquery.NewListCronJobsHandler,
		NewUpdateCronJobHandler,
		NewTriggerCronJobHandler,
		cronauditquery.NewListCronCallAuditsHandler,
		demoauditquery.NewListDemoAccessAuditsHandler,
		demoauditquery.NewListDemoAccessAuditOptionsHandler,
		cronauditquery.NewListCronCallAuditOptionsHandler,
		sessionquery.NewListSessionsByUserHandler,
		harnessquery.NewListHarnessRulesHandler,
		harnesscommand.NewCreateHarnessRuleHandler,
		harnesscommand.NewUpdateHarnessRuleHandler,
		harnesscommand.NewDeleteHarnessRuleHandler,
		harnessquery.NewPreviewHarnessHandler,
		sessionquery.NewGetSessionByUserHandler,
		sessionquery.NewGetSessionMetaByUserHandler,
		sessionquery.NewListSessionMessagesHandler,
		sessionquery.NewListSessionQuestionsHandler,
		sessionquery.NewGetSessionImageHandler,
		sessionquery.NewListSessionToolsHandler,
		sessioncommand.NewDeleteSessionHandler,
		sessioncommand.NewScoreSessionHandler,
		sessioncommand.NewDeleteScoreSessionHandler,
		sessioncommand.NewCreateShareHandler,
		NewSessionOptionHandler,
		usecase.NewListOpenAIModels,
		usecase.NewGoogleNative,
		usecase.NewListAnthropicModels,
		fx.Annotate(
			usecase.NewListClientModels,
			fx.As(new(port.ListClientModelsHandler)),
		),
		usecase.NewCountTokens,
		usecase.NewOpenAIUseCase,
		usecase.NewAnthropicUseCase,
		triggerapp.NewTriggerService,
		NewTriggerChecker,
		NewTriggerHitRecorder,
		NewCreateTriggerHandler,
		NewUpdateTriggerHandler,
		NewDeleteTriggerHandler,
		triggerquery.NewListTriggerHandler,
		NewRuntimeMetricsHandler,
		datasetquery.NewPreviewDatasetHandler,
		datasetquery.NewExportDatasetHandler,
		datasetquery.NewPreviewFormatDatasetHandler,
	),
)

type refreshTokensParams struct {
	fx.In

	UserRepo      identity.UserRepository
	AccessSigner  identityservice.TokenSigner `name:"accessSigner"`
	RefreshSigner identityservice.TokenSigner `name:"refreshSigner"`
}

func NewRefreshTokensHandler(params refreshTokensParams) identityport.RefreshTokensHandler {
	return identitycommand.NewRefreshTokensHandler(params.UserRepo, params.AccessSigner, params.RefreshSigner)
}

type handleCallbackParams struct {
	fx.In

	Platforms     map[string]oauthsvc.Platform
	UserRepo      identity.UserRepository
	AccessSigner  identityservice.TokenSigner `name:"accessSigner"`
	RefreshSigner identityservice.TokenSigner `name:"refreshSigner"`
	StateManager  oauthsvc.StateManager
}

func NewHandleCallbackHandler(params handleCallbackParams) oauthport.HandleCallbackHandler {
	return appoauth.NewHandleCallbackHandler(
		params.Platforms,
		params.UserRepo,
		params.AccessSigner,
		params.RefreshSigner,
		params.StateManager,
	)
}

func NewListModelHandler(endpointRepo llmproxy.EndpointRepository, modelRepo llmproxy.ModelRepository, userRepo identity.UserRepository) modelport.ListModelHandler {
	return modelquery.NewListModelHandler(modelRepo, endpointRepo, userRepo)
}

func NewApproveUserHandler(repo identity.UserRepository, cache *redis.Client) identityport.ApproveUserHandler {
	return identitycommand.NewApproveUserHandler(repo, invalidateJWTUserCache(cache))
}

func NewDemoteUserHandler(repo identity.UserRepository, cache *redis.Client) identityport.DemoteUserHandler {
	return identitycommand.NewDemoteUserHandler(repo, invalidateJWTUserCache(cache))
}

func NewDeleteUserHandler(repo identity.UserRepository, cache *redis.Client) identityport.DeleteUserHandler {
	return identitycommand.NewDeleteUserHandler(repo, invalidateJWTUserCache(cache))
}

func NewSetDemoUserHandler(repo identity.UserRepository, cache *redis.Client) identityport.SetDemoUserHandler {
	return identitycommand.NewSetDemoUserHandler(repo, invalidateJWTUserCache(cache))
}

func NewRestoreDemoUserHandler(repo identity.UserRepository, cache *redis.Client) identityport.RestoreDemoUserHandler {
	return identitycommand.NewRestoreDemoUserHandler(repo, invalidateJWTUserCache(cache))
}

// NewIssueAPIKeyHandler 装配签发处理器：附带按用户串行化的 Redis 锁，避免并发超额。
func NewIssueAPIKeyHandler(
	repo apikey.APIKeyRepository,
	generator apikeyservice.APIKeyGenerator,
	userExistsCh apikeycommand.UserExistenceChecker,
	cache *redis.Client,
) apikeyport.IssueAPIKeyHandler {
	var locker lock.Locker
	if cache != nil {
		locker = lock.NewLocker(cache)
	}
	return apikeycommand.NewIssueAPIKeyHandler(repo, generator, userExistsCh, locker)
}

// NewRevokeAPIKeyHandler 装配吊销处理器：删除成功后立即失效 API Key 鉴权缓存。
func NewRevokeAPIKeyHandler(
	repo apikey.APIKeyRepository,
	cache *redis.Client,
) apikeyport.RevokeAPIKeyHandler {
	markAuth := func(ctx context.Context, secret string) error {
		if cache == nil || secret == "" {
			return nil
		}
		sum := sha256.Sum256([]byte(secret))
		key := fmt.Sprintf(constant.APIKeyAuthKeyTemplate, hex.EncodeToString(sum[:]))
		return cache.Set(ctx, key, constant.APIKeyAuthRevoked, constant.APIKeyAuthRevocationTTL).Err()
	}
	block := func(ctx context.Context, ownerID, keyID uint, secret string) error {
		if cache != nil && ownerID != 0 {
			revoked := fmt.Sprintf(constant.AgentRevokedKeyTemplate, ownerID, keyID)
			if err := cache.Set(ctx, revoked, 1, constant.AgentRevokedTTL).Err(); err != nil {
				return err
			}
		}
		return markAuth(ctx, secret)
	}
	// 滚动升级期间旧副本仍可能直接 SET，删除完成后再覆盖一次。
	invalidate := func(ctx context.Context, secret string) {
		if err := markAuth(ctx, secret); err != nil {
			logger.WithCtx(ctx).Warn("[APIKeyCommand] Failed to refresh api key revocation", zap.Error(err))
		}
	}
	return apikeycommand.NewRevokeAPIKeyHandler(repo, invalidate, block)
}

type demoLoginParams struct {
	fx.In

	ConfigRepo     demoport.DemoConfigRepository
	UserRepo       identity.UserRepository
	AccessSigner   identityservice.TokenSigner `name:"accessSigner"`
	RefreshSigner  identityservice.TokenSigner `name:"refreshSigner"`
	AuditSubmitter demoport.DemoSubmitter
}

func NewDemoLoginHandler(params demoLoginParams) demoport.DemoLoginHandler {
	return democommand.NewDemoLoginHandler(
		params.ConfigRepo, params.UserRepo,
		params.AccessSigner, params.RefreshSigner,
		params.AuditSubmitter,
	)
}

// NewDemoAccessAuditSubmitter 把 PoolManager 适配为 DemoSubmitter 窄接口
//
// PoolManager 已实现 SubmitDemoAccessAuditTask 方法，天然满足接口。
func NewDemoAccessAuditSubmitter(pm *pool.PoolManager) demoport.DemoSubmitter {
	return pm
}

// invalidateJWTUserCache 构造删除 Redis jwt:user:{id} 缓存的回调
//
// 用户删除/权限变更后调用，使 JwtMiddleware 的用户缓存立即失效（TTL 内不再以旧状态放行）。
func invalidateJWTUserCache(cache *redis.Client) func(ctx context.Context, userID uint) {
	return func(ctx context.Context, userID uint) {
		if cache == nil {
			return
		}
		key := fmt.Sprintf(constant.JWTUserCacheKeyTemplate, userID)
		if err := cache.Del(ctx, key).Err(); err != nil {
			logger.WithCtx(ctx).Warn("[IdentityCommand] Failed to invalidate jwt user cache",
				zap.Error(err), zap.Uint("userID", userID), zap.String("key", key))
		}
	}
}

func NewListAuditLogsByUserHandler(repo modelcall.AuditRepository, apiKeyRepo apikey.APIKeyRepository) auditquery.ListAuditLogsByUserHandler {
	return auditquery.NewListAuditLogsByUserHandler(repo, apiKeyRepo)
}

func NewListAuditOptionHandler(repo modelcall.AuditRepository, apiKeyRepo apikey.APIKeyRepository) auditquery.ListAuditOptionHandler {
	return auditquery.NewListAuditOptionHandler(repo, apiKeyRepo)
}

// NewDashboardService 构造 dashboard 查询服务（审计仓储提供 Key 归属，规则仓储提供 harness 指纹）
func NewDashboardService(repo modelcall.DashboardRepository, apiKeyRepo apikey.APIKeyRepository, auditRepo modelcall.AuditRepository, rules agentharness.RuleRepository) auditport.DashboardService {
	return auditquery.NewDashboardService(repo, apiKeyRepo, auditRepo, rules)
}

func NewSessionOptionHandler(readRepo session.SessionReadRepository, apiKeyRepo apikey.APIKeyRepository, rules agentharness.RuleRepository) sessionport.ListSessionOptionHandler {
	return sessionquery.NewListSessionOptionHandler(readRepo, apiKeyRepo, rules)
}

func NewTriggerChecker(svc *triggerapp.TriggerService) usecase.TriggerChecker {
	return svc
}

func NewTriggerHitRecorder(triggerCache *cache.TriggerHitCache) triggerport.HitRecorder {
	return triggerCache
}

func NewCreateTriggerHandler(repo triggerdomain.TriggerRepository, svc *triggerapp.TriggerService) triggerport.CreateTriggerHandler {
	return triggercommand.NewCreateTriggerHandler(
		repo,
		func(ctx context.Context) { _ = svc.Rebuild(ctx) }, //nolint:errcheck // 本进程立即生效路径，失败由 A/B/C 通道重试
		svc.NotifyChanged,
	)
}

func NewUpdateTriggerHandler(repo triggerdomain.TriggerRepository, svc *triggerapp.TriggerService) triggerport.UpdateTriggerHandler {
	return triggercommand.NewUpdateTriggerHandler(
		repo,
		func(ctx context.Context) { _ = svc.Rebuild(ctx) }, //nolint:errcheck // 本进程立即生效路径，失败由 A/B/C 通道重试
		svc.NotifyChanged,
	)
}

func NewDeleteTriggerHandler(repo triggerdomain.TriggerRepository, svc *triggerapp.TriggerService) triggerport.DeleteTriggerHandler {
	return triggercommand.NewDeleteTriggerHandler(
		repo,
		func(ctx context.Context) { _ = svc.Rebuild(ctx) }, //nolint:errcheck // 本进程立即生效路径，失败由 A/B/C 通道重试
		svc.NotifyChanged,
	)
}

func NewRuntimeMetricsHandler(runtimeCache *cache.RuntimeMetricsCache) metricsport.RuntimeMetricsService {
	return metricsquery.NewRuntimeMetricsHandler(runtimeCache)
}

func NewUpdateCronJobHandler(repo cronmgmtport.CronJobRepository, manager *cronpkg.CronManager) cronmgmtport.UpdateCronJobHandler {
	return cronmgmtcommand.NewUpdateCronJobHandler(repo, manager)
}

func NewTriggerCronJobHandler(manager *cronpkg.CronManager) cronmgmtport.TriggerCronJobHandler {
	return cronmgmtcommand.NewTriggerCronJobHandler(manager)
}
