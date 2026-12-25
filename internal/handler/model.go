package handler

import (
	"context"

	"github.com/samber/lo"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/api/response"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	commonmodel "github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

type ModelHandler interface {
	HandleCreateModel(ctx context.Context, req *dto.CreateModelReq) (*dto.HTTPResponse[*dto.EmptyRsp], error)
	HandleUpdateModel(ctx context.Context, req *dto.UpdateModelReq) (*dto.HTTPResponse[*dto.ModelUpdateRsp], error)
	HandleDeleteModel(ctx context.Context, req *dto.DeleteModelReq) (*dto.HTTPResponse[*dto.EmptyRsp], error)
	HandleListModels(ctx context.Context, req *dto.ListModelsReq) (*dto.HTTPResponse[*dto.ListModelsRsp], error)
	HandlePrefillSpec(ctx context.Context, req *dto.ModelSpecPrefillReq) (*dto.HTTPResponse[*dto.ModelSpecPrefillRsp], error)
}

type ModelDependencies struct {
	Create  port.CreateModelHandler
	Update  port.UpdateModelHandler
	Delete  port.DeleteModelHandler
	List    port.ListModelHandler
	Prefill port.PrefillSpecHandler
}

type modelHandler struct {
	create  port.CreateModelHandler
	update  port.UpdateModelHandler
	delete  port.DeleteModelHandler
	list    port.ListModelHandler
	prefill port.PrefillSpecHandler
}

func NewModelHandler(deps ModelDependencies) ModelHandler {
	return &modelHandler{
		create:  deps.Create,
		update:  deps.Update,
		delete:  deps.Delete,
		list:    deps.List,
		prefill: deps.Prefill,
	}
}

func (h *modelHandler) HandleCreateModel(ctx context.Context, req *dto.CreateModelReq) (*dto.HTTPResponse[*dto.EmptyRsp], error) {
	rsp := &dto.EmptyRsp{}
	userID := util.CtxValueUint(ctx, constant.CtxKeyUserID)
	scope, err := scopeFor(ctx, util.CtxValuePermission(ctx))
	if err != nil {
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrUnauthorized.BizError())
	}

	pricing, perr := port.PricingFromDTO(req.Body.Pricing)
	if perr != nil {
		return nil, response.NewHumaBizError(ctx, perr, ierr.ErrValidation.BizError())
	}

	_, err = h.create.Handle(ctx, port.CreateModelCommand{
		ScopeUserID:      scope,
		IsAdmin:          util.CtxValuePermission(ctx) == enum.PermissionAdmin,
		Alias:            req.Body.Alias,
		ModelID:          req.Body.ModelID,
		UpstreamModel:    req.Body.UpstreamModel,
		EndpointID:       req.Body.EndpointID,
		ContextLength:    req.Body.ContextLength,
		MaxOutputTokens:  req.Body.MaxOutputTokens,
		Capabilities:     req.Body.Capabilities,
		ReasoningEfforts: req.Body.ReasoningEfforts,
		Priority:         req.Body.Priority,
		Weight:           req.Body.Weight,
		Pricing:          pricing,
	})
	if err != nil {
		logger.WithCtx(ctx).Error("[ModelHandler] Create model failed", zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}

	logger.WithCtx(ctx).Info("[ModelHandler] Create model success",
		zap.Uint("userID", userID), zap.String("alias", req.Body.Alias))
	return response.WrapHTTPResponse(rsp, nil)
}

func (h *modelHandler) HandleUpdateModel(ctx context.Context, req *dto.UpdateModelReq) (*dto.HTTPResponse[*dto.ModelUpdateRsp], error) {
	rsp := &dto.ModelUpdateRsp{}
	scope, err := scopeFor(ctx, util.CtxValuePermission(ctx))
	if err != nil {
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrUnauthorized.BizError())
	}

	cmd := port.UpdateModelCommand{
		ScopeUserID:      scope,
		IsAdmin:          util.CtxValuePermission(ctx) == enum.PermissionAdmin,
		ID:               req.ID,
		Alias:            req.Body.Alias,
		UpstreamModel:    req.Body.UpstreamModel,
		EndpointID:       req.Body.EndpointID,
		Enabled:          req.Body.Enabled,
		ContextLength:    req.Body.ContextLength,
		MaxOutputTokens:  req.Body.MaxOutputTokens,
		Capabilities:     req.Body.Capabilities,
		ReasoningEfforts: req.Body.ReasoningEfforts,
		ModelID:          req.Body.ModelID,
		SyncHistory:      req.Body.SyncHistory,
		Priority:         req.Body.Priority,
		Weight:           req.Body.Weight,
	}
	if req.Body.Pricing != nil {
		pricing, perr := port.PricingFromDTO(req.Body.Pricing)
		if perr != nil {
			return nil, response.NewHumaBizError(ctx, perr, ierr.ErrValidation.BizError())
		}
		cmd.Pricing = pricing
		cmd.PricingSet = true
	}
	counts, err := h.update.Handle(ctx, cmd)
	if err != nil {
		logger.WithCtx(ctx).Error("[ModelHandler] Update model failed", zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}
	rsp.AuditCount = counts.AuditCount
	rsp.SessionCount = counts.SessionCount
	rsp.MessageCount = counts.MessageCount
	return response.WrapHTTPResponse(rsp, nil)
}

func (h *modelHandler) HandleDeleteModel(ctx context.Context, req *dto.DeleteModelReq) (*dto.HTTPResponse[*dto.EmptyRsp], error) {
	rsp := &dto.EmptyRsp{}
	scope, err := scopeFor(ctx, util.CtxValuePermission(ctx))
	if err != nil {
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrUnauthorized.BizError())
	}

	err = h.delete.Handle(ctx, port.DeleteModelCommand{
		ScopeUserID: scope,
		ModelID:     req.ID,
		IsAdmin:     util.CtxValuePermission(ctx) == enum.PermissionAdmin,
	})
	if err != nil {
		logger.WithCtx(ctx).Error("[ModelHandler] Delete model failed", zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}
	return response.WrapHTTPResponse(rsp, nil)
}

// HandleListModels 平铺模型列表查询（Web 管理端）
//
// scope 用 *uint 三态：admin → nil（全量），非 admin → 自身，未认证 → 401。
func (h *modelHandler) HandleListModels(ctx context.Context, req *dto.ListModelsReq) (*dto.HTTPResponse[*dto.ListModelsRsp], error) {
	rsp := &dto.ListModelsRsp{}
	perm := util.CtxValuePermission(ctx)
	scope, err := scopeFor(ctx, perm)
	if err != nil {
		logger.WithCtx(ctx).Warn("[ModelHandler] List models rejected", zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrUnauthorized.BizError())
	}

	// 归属筛选只可收窄管理员视角；普通用户不得用请求参数替换自己的 scope。
	if perm == enum.PermissionAdmin && req.OwnerUserID != 0 {
		scope = &req.OwnerUserID
	}

	views, pageInfo, err := h.list.Handle(ctx, port.ListModelQuery{
		CommonParam: commonmodel.CommonParam{
			PageParam:  commonmodel.PageParam{Page: req.Page, PageSize: req.PageSize},
			QueryParam: commonmodel.QueryParam{Query: req.Query},
			SortParam:  commonmodel.SortParam{Sort: req.Sort, SortField: req.SortField},
		},
		IsDemo:        perm == enum.PermissionDemo,
		ScopeUserID:   scope,
		Username:      req.Username,
		Status:        req.Status,
		EndpointID:    req.EndpointID,
		Capability:    req.Capability,
		MissingOnly:   req.MissingOnly,
		IncludePublic: perm != enum.PermissionAdmin,
	})
	if err != nil {
		logger.WithCtx(ctx).Error("[ModelHandler] List models failed", zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}

	rsp.Items = lo.Map(views, func(v *port.ListModelView, _ int) *dto.ModelListItem {
		return toModelListItem(v)
	})
	rsp.PageInfo = pageInfo
	return response.WrapHTTPResponse(rsp, nil)
}

func toModelListItem(v *port.ListModelView) *dto.ModelListItem {
	item := &dto.ModelListItem{
		ID:               v.ID,
		User:             toUpstreamUserItem(v.User),
		Alias:            v.Alias,
		ModelID:          v.ModelID,
		UpstreamModel:    v.UpstreamModel,
		Enabled:          v.Enabled,
		Priority:         v.Priority,
		Weight:           v.Weight,
		ContextLength:    v.ContextLength,
		MaxOutputTokens:  v.MaxOutputTokens,
		Capabilities:     v.Capabilities,
		ReasoningEfforts: v.ReasoningEfforts,
		Pricing:          port.PricingToDTO(v.Pricing),
		ConfigMissing:    v.ConfigMissing,
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
	if v.Endpoint != nil {
		item.Endpoint = &dto.ModelListEndpointItem{ID: v.Endpoint.ID, Name: v.Endpoint.Name, Visibility: v.Endpoint.Visibility}
	}
	return item
}

// HandlePrefillSpec models.dev 模型规格导入（仅填充表单，未命中/失败降级为 found=false）
func (h *modelHandler) HandlePrefillSpec(ctx context.Context, req *dto.ModelSpecPrefillReq) (*dto.HTTPResponse[*dto.ModelSpecPrefillRsp], error) {
	rsp := &dto.ModelSpecPrefillRsp{}
	res, err := h.prefill.Handle(ctx, port.PrefillSpecQuery{UpstreamModel: req.UpstreamModel})
	if err != nil || res == nil {
		rsp.LookupIssue = enum.PrefillUnavailable
		return response.WrapHTTPResponse(rsp, nil)
	}
	rsp.LookupIssue = res.LookupIssue
	if res.Found {
		rsp.Found = true
		rsp.SourceProvider = res.SourceProvider
		rsp.SpecIssues = res.SpecIssues
		rsp.PricingIssue = res.PricingIssue
		rsp.ContextLength = res.ContextLength
		rsp.MaxOutputTokens = res.MaxOutputTokens
		rsp.Capabilities = res.InputModalities
		rsp.ReasoningEfforts = res.ReasoningEfforts
		if res.PricingIssue == "" && len(res.Rules) > 0 {
			rsp.Pricing = &dto.PricingDTO{Currency: res.Currency, Rules: res.Rules}
		}
	}
	return response.WrapHTTPResponse(rsp, nil)
}
