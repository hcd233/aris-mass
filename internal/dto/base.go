package dto

import (
	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

// HTTPResponse HTTP响应
type HTTPResponse[BodyT any] struct {
	Body BodyT `json:"data"`
}

// SSEResponse SSE响应
type SSEResponse struct {
	DataType enum.SSEDataType       `json:"dataType" doc:"Data type"`
	Status   enum.SSEStatus         `json:"status" doc:"Status"`
	Data     sonic.NoCopyRawMessage `json:"data" doc:"Data"`
}
