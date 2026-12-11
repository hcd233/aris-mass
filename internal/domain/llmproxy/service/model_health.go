package service

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

// ModelHealthEntry 一条模型不可用证据：端点与上游真实模型名。
type ModelHealthEntry struct {
	EndpointID    uint
	UpstreamModel string
}

// ModelHealth 模型不可用证据的读写端口（Redis 实现，读写失败 fail-open）。
type ModelHealth interface {
	// Unavailable 该端点上的上游模型当前是否有不可用证据。
	Unavailable(ctx context.Context, endpointID uint, upstreamModel string) bool
	// Mark 写入/刷新证据；实现自行按常量设置 TTL。
	Mark(ctx context.Context, endpointID uint, upstreamModel string)
	// Clear 删除证据（任意一次成功调用后调用）。
	Clear(ctx context.Context, endpointID uint, upstreamModel string)
	// List 扫描当前证据，最多返回 limit 条；用于主动探测。
	List(ctx context.Context, limit int) ([]ModelHealthEntry, error)
}

// IsModelNotFound 判断上游错误是否为「模型不存在」语义。
//
// 仅识别 404 + 协议错误码/错误类型，避免把普通 404（地址错误、网关页面）
// 误判为模型问题。
func IsModelNotFound(statusCode int, body []byte) bool {
	if statusCode != http.StatusNotFound {
		return false
	}
	lower := bytes.ToLower(body)
	if bytes.Contains(lower, []byte(constant.ModelNotFoundCodeOpenAI)) ||
		bytes.Contains(lower, []byte(constant.ModelNotFoundTypeAnthropic)) {
		return true
	}
	message := string(lower)
	return strings.Contains(message, constant.ModelErrorKeywordModel) &&
		(strings.Contains(message, constant.ModelErrorKeywordNotFound) ||
			strings.Contains(message, constant.ModelErrorKeywordDoesNotExist) ||
			strings.Contains(message, constant.ModelErrorKeywordUnsupported))
}
