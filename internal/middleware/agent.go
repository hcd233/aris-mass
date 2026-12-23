package middleware

import (
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

func isAgentPath(path string) bool {
	return strings.HasPrefix(path, constant.WebAPIPrefix+constant.AgentGroupPath+"/") ||
		strings.HasPrefix(path, constant.CLIAPIPrefix+constant.AgentGroupPath+"/")
}

// AgentResponseHeaders 在鉴权和限流前设置，避免失败响应继承默认缓存策略。
func AgentResponseHeaders(ctx huma.Context, next func(huma.Context)) {
	if isAgentPath(ctx.Operation().Path) {
		ctx.SetHeader(constant.HTTPHeaderCacheControl, constant.HTTPCacheControlNoStore)
		ctx.SetHeader(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	}
	next(ctx)
}
