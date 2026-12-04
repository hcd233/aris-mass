package router

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	demoport "github.com/hcd233/aris-mass/internal/application/demo/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/handler"
	"github.com/hcd233/aris-mass/internal/middleware"
	"github.com/redis/go-redis/v9"
)

// initUpstreamRouter 初始化 Upstream 分组视图路由（JWT 鉴权）
func initUpstreamRouter(upstreamGroup huma.API, upstreamHandler handler.UpstreamHandler, cache *redis.Client, demoAccessor demoport.DemoModuleAccessor, auditSubmitter demoport.DemoSubmitter) {
	upstreamGroup.UseMiddleware(middleware.TokenBucketRateLimiterMiddleware(
		cache, "upstreamManage", constant.CtxKeyUserID, constant.PeriodManageAPIKey, constant.LimitManageAPIKey,
	))

	huma.Register(upstreamGroup, huma.Operation{
		OperationID: "listUpstream",
		Method:      http.MethodGet,
		Path:        constant.RoutePathList,
		Summary:     "ListUpstream",
		Description: "List endpoint-grouped upstream configurations",
		Tags:        []string{constant.TagUpstream},
		Security: []map[string][]string{
			{constant.SecuritySchemeJWT: {}},
		},
		Middlewares: huma.Middlewares{
			middleware.LimitUserPermissionWithDemoMiddleware("listUpstream", enum.PermissionUser, enum.DemoModuleUpstream, demoAccessor, auditSubmitter),
		},
	}, upstreamHandler.HandleListUpstream)

	huma.Register(upstreamGroup, huma.Operation{
		OperationID: "listEndpointOptions",
		Method:      http.MethodGet,
		Path:        "/endpoint-options",
		Summary:     "ListEndpointOptions",
		Description: "Search visible endpoint IDs and names",
		Tags:        []string{constant.TagUpstream},
		Security:    []map[string][]string{{constant.SecuritySchemeJWT: {}}},
		Middlewares: huma.Middlewares{
			middleware.LimitUserPermissionWithDemoMiddleware("listEndpointOptions", enum.PermissionUser, enum.DemoModuleUpstream, demoAccessor, auditSubmitter),
		},
	}, upstreamHandler.HandleListEndpointOptions)
}
