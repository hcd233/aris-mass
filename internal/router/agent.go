package router

import (
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humafiber"
	"github.com/gofiber/fiber/v3"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/api/response"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/handler"
	"github.com/hcd233/aris-mass/internal/i18n"
	"github.com/hcd233/aris-mass/internal/middleware"
)

func newAgentGroup(parent huma.API) *huma.Group {
	group := huma.NewGroup(parent, constant.AgentGroupPath)
	group.UseMiddleware(middleware.LimitUserPermissionMiddleware("agent", enum.PermissionUser))
	// Huma 的字段校验错误可能拼入原始值。仅在本分组替换为稳定的业务文案。
	group.UseTransformer(func(ctx huma.Context, _ string, v any) (any, error) {
		var biz *model.Error
		if err, ok := v.(error); ok && errors.As(err, &biz) && biz.Code == constant.BizErrorCodeBadRequest {
			return response.NewHumaBizErrorFromModel(ctx.Context(), ierr.ErrBadRequest.BizError()), nil
		}
		return v, nil
	})
	return group
}

func agentPageLimit(ctx huma.Context, next func(huma.Context)) {
	// 必须限制解码前的实际字节，包括空白。压缩请求还需限制解压后的 JSON。
	f := humafiber.Unwrap(ctx)
	if len(f.BodyRaw()) > constant.AgentMaxPageBytes || len(f.Body()) > constant.AgentMaxPageBytes {
		lo.Must0(response.WriteErrorHTTPResponse(ctx, fiber.StatusOK, ierr.ErrBadRequest.BizError().Localize(i18n.FromCtx(ctx.Context()))))
		return
	}
	next(ctx)
}

func initAgentCLIRouter(group huma.API, h handler.AgentHandler) {
	operation := func(id, path string) huma.Operation {
		op := huma.Operation{
			OperationID: id, Method: http.MethodPost, Path: path,
			Tags: []string{constant.TagClient}, Security: []map[string][]string{{constant.SecuritySchemeAPIKey: {}}},
			RejectUnknownQueryParameters: true,
		}
		if path == constant.AgentReportRoutePath || path == constant.AgentEventRoutePath {
			op.Middlewares = huma.Middlewares{agentPageLimit}
		}
		return op
	}
	huma.Register(group, operation("registerAgent", constant.AgentRegisterRoutePath), h.HandleRegister)
	huma.Register(group, operation("reportAgent", constant.AgentReportRoutePath), h.HandleReport)
	huma.Register(group, operation("pollAgent", constant.AgentPollRoutePath), h.HandlePoll)
	huma.Register(group, operation("appendAgentEvents", constant.AgentEventRoutePath), h.HandleEvent)
	huma.Register(group, operation("offlineAgent", constant.AgentOfflineRoutePath), h.HandleOffline)
}

func initAgentWebRouter(group huma.API, h handler.AgentHandler) {
	operation := func(method, id, path string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: path, Tags: []string{"Agent"},
			Security:                     []map[string][]string{{constant.SecuritySchemeJWT: {}}},
			RejectUnknownQueryParameters: true,
		}
	}
	huma.Register(group, operation(http.MethodGet, "listAgentMachines", constant.AgentMachineListRoutePath), h.HandleMachines)
	huma.Register(group, operation(http.MethodGet, "getAgentCatalog", constant.AgentCatalogRoutePath), h.HandleCatalog)
	huma.Register(group, operation(http.MethodPost, "submitAgentTask", constant.AgentTaskRoutePath), h.HandleSubmit)
	huma.Register(group, operation(http.MethodGet, "getAgentTask", constant.AgentTaskRoutePath), h.HandleTask)
	huma.Register(group, operation(http.MethodGet, "latestAgentTask", constant.AgentTaskLatestRoutePath), h.HandleLatest)
	huma.Register(group, operation(http.MethodGet, "streamAgentTask", constant.AgentTaskStreamRoutePath), h.HandleStream)
}
