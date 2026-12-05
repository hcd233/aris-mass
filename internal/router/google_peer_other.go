//go:build !linux && !darwin

package router

import (
	"context"
	"net"
)

// 非部署平台仍通过写错误、请求超时或关闭广播取消上游。
func watchGooglePeer(net.Conn, context.CancelFunc) func() { return func() {} }
