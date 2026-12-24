package util

import (
	"context"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/samber/mo"
)

// CopyContextValues 复制上下文值
func CopyContextValues(src context.Context) (dst context.Context) {
	dst = context.Background()
	dst = context.WithValue(dst, constant.CtxKeyTraceID, src.Value(constant.CtxKeyTraceID))
	dst = context.WithValue(dst, constant.CtxKeyUserID, src.Value(constant.CtxKeyUserID))
	dst = context.WithValue(dst, constant.CtxKeyUserName, src.Value(constant.CtxKeyUserName))
	dst = context.WithValue(dst, constant.CtxKeyPermission, src.Value(constant.CtxKeyPermission))
	dst = context.WithValue(dst, constant.CtxKeyAPIKeyID, src.Value(constant.CtxKeyAPIKeyID))
	dst = context.WithValue(dst, constant.CtxKeyAPIKeyName, src.Value(constant.CtxKeyAPIKeyName))
	dst = context.WithValue(dst, constant.CtxKeyClient, src.Value(constant.CtxKeyClient))
	dst = context.WithValue(dst, constant.CtxKeyPassthroughHeaders, src.Value(constant.CtxKeyPassthroughHeaders))
	dst = context.WithValue(dst, constant.CtxKeyPassthroughResponseHeaders, src.Value(constant.CtxKeyPassthroughResponseHeaders))
	return dst
}

// GetPassthroughResponseHeaders 从上下文中获取上游透传的响应头
func GetPassthroughResponseHeaders(ctx context.Context) map[string]string {
	v, ok := ctx.Value(constant.CtxKeyPassthroughResponseHeaders).(map[string]string)
	return mo.TupleToOption(v, ok).OrElse(nil)
}

// GetPassthroughHeaders 从上下文中获取透传的请求头
func GetPassthroughHeaders(ctx context.Context) map[string]string {
	v, ok := ctx.Value(constant.CtxKeyPassthroughHeaders).(map[string]string)
	return mo.TupleToOption(v, ok).OrElse(nil)
}

// CtxValueString 安全获取上下文中的字符串值
func CtxValueString(ctx context.Context, key enum.CtxKey) string {
	v, ok := ctx.Value(key).(string)
	return mo.TupleToOption(v, ok).OrElse("")
}

// CtxValueUint 安全获取上下文中的uint值
func CtxValueUint(ctx context.Context, key enum.CtxKey) uint {
	if v, ok := ctx.Value(key).(uint); ok {
		return v
	}
	if n, ok := ctx.Value(key).(int); ok && n >= 0 {
		return uint(n)
	}
	return 0
}

// CtxValueTime 对缺失或错误类型返回零时间，过期校验可直接拒绝。
func CtxValueTime(ctx context.Context, key enum.CtxKey) time.Time {
	v, _ := ctx.Value(key).(time.Time)
	return v
}

// CtxValueBool 安全获取上下文中的 bool 值
func CtxValueBool(ctx context.Context, key enum.CtxKey) bool {
	v, ok := ctx.Value(key).(bool)
	return mo.TupleToOption(v, ok).OrElse(false)
}

// CtxValuePermission 安全获取上下文中的 Permission 值
//
// JWT 中间件存入的是 enum.Permission（named string），无法用 v.(string) 断言，需单独处理。
func CtxValuePermission(ctx context.Context) enum.Permission {
	v := ctx.Value(constant.CtxKeyPermission)
	if p, ok := v.(enum.Permission); ok {
		return p
	}
	if s, ok := v.(string); ok {
		return enum.Permission(s)
	}
	return ""
}

// OAuthStateSink 承载登录发起生成的 state，供中间件在响应前写入浏览器绑定 Cookie。
type OAuthStateSink struct {
	state string
}

// Set 记录本次登录生成的 state。
func (s *OAuthStateSink) Set(state string) {
	if s != nil {
		s.state = state
	}
}

// Get 读取本次登录生成的 state。
func (s *OAuthStateSink) Get() string {
	if s == nil {
		return ""
	}
	return s.state
}

// OAuthStateSinkFromCtx 从上下文取出登录发起中间件注入的 state 回填槽。
func OAuthStateSinkFromCtx(ctx context.Context) *OAuthStateSink {
	v, _ := ctx.Value(constant.CtxKeyOAuthStateSink).(*OAuthStateSink)
	return v
}
