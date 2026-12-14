// Package handler OAuth2处理器
package handler

import (
	"context"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/api/response"
	"github.com/hcd233/aris-mass/internal/application/oauth2/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/hcd233/aris-mass/internal/util"
)

// Oauth2Handler OAuth2处理器接口
type Oauth2Handler interface {
	HandleLogin(ctx context.Context, req *dto.LoginReq) (*dto.HTTPResponse[*dto.LoginResp], error)
	HandleCallback(ctx context.Context, req *dto.CallbackReq) (*dto.HTTPResponse[*dto.CallbackRsp], error)
}

// Oauth2Dependencies OAuth2Handler 依赖项（用于依赖注入）
type Oauth2Dependencies struct {
	Initiate port.InitiateLoginHandler
	Callback port.HandleCallbackHandler
}

type oauth2Handler struct {
	initiate port.InitiateLoginHandler
	callback port.HandleCallbackHandler
}

// NewOauth2Handler 创建OAuth2处理器
//
//   - deps：依赖项（由调用方注入，避免 handler 直接实例化 infrastructure）
func NewOauth2Handler(deps Oauth2Dependencies) Oauth2Handler {
	return &oauth2Handler{
		initiate: deps.Initiate,
		callback: deps.Callback,
	}
}

// HandleLogin OAuth2登录
func (h *oauth2Handler) HandleLogin(ctx context.Context, req *dto.LoginReq) (*dto.HTTPResponse[*dto.LoginResp], error) {
	rsp := &dto.LoginResp{}
	result, err := h.initiate.Handle(ctx, port.InitiateLoginCommand{Platform: req.Platform})
	if err != nil {
		logger.WithCtx(ctx).Error("[OAuth2Handler] Initiate login failed",
			zap.String("platform", req.Platform), zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}
	rsp.RedirectURL = result.RedirectURL
	if sink := util.OAuthStateSinkFromCtx(ctx); sink != nil {
		sink.Set(result.State)
	}
	return response.WrapHTTPResponse(rsp, nil)
}

// HandleCallback OAuth2回调
func (h *oauth2Handler) HandleCallback(ctx context.Context, req *dto.CallbackReq) (*dto.HTTPResponse[*dto.CallbackRsp], error) {
	rsp := &dto.CallbackRsp{}
	result, err := h.callback.Handle(ctx, port.HandleCallbackCommand{
		Platform:    req.Body.Platform,
		Code:        req.Body.Code,
		State:       req.Body.State,
		StateCookie: util.CtxValueString(ctx, constant.CtxKeyOAuthStateCookie),
	})
	if err != nil {
		logger.WithCtx(ctx).Error("[OAuth2Handler] Callback failed",
			zap.String("platform", req.Body.Platform), zap.Error(err))
		return nil, response.NewHumaBizError(ctx, err, ierr.ErrInternal.BizError())
	}
	rsp.AccessToken = result.TokenPair.AccessToken()
	rsp.RefreshToken = result.TokenPair.RefreshToken()
	return response.WrapHTTPResponse(rsp, nil)
}
