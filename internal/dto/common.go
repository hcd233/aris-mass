package dto

import "github.com/hcd233/aris-mass/internal/common/model"

// CommonRsp 通用响应
type CommonRsp struct {
	Error *model.Error `json:"error,omitempty" doc:"Error body"`
}

// EmptyReq 空请求
type EmptyReq struct{}

// EmptyRsp 空响应
type EmptyRsp struct {
	CommonRsp
}
