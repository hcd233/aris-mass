// Package httpclient 通用 HTTP 客户端模块
package httpclient

import (
	"crypto/tls"
	"net"
	"net/http"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/logger"
	"go.uber.org/zap"
)

var client *http.Client
var subscriptionClient *http.Client

// GetHTTPClient 获取通用 HTTP 客户端单例
func GetHTTPClient() *http.Client {
	return client
}

// GetEndpointHTTPClient 按上游认证类型选择 HTTP 客户端。
func GetEndpointHTTPClient(authType enum.EndpointAuthType) *http.Client {
	if authType.IsOAuth() && subscriptionClient != nil {
		return subscriptionClient
	}
	return client
}

// InitHTTPClient 初始化通用 HTTP 客户端
//
// Transport 细粒度超时配置：
//   - DialContext: 连接建立超时 10s
//   - TLSHandshakeTimeout: TLS 握手超时 10s
//   - ResponseHeaderTimeout: 等待响应头超时 30s（仅约束首字节，不影响流式读取）
//   - MaxIdleConns: 全局空闲连接上限 100
//   - MaxIdleConnsPerHost: 每个 host 空闲连接上限 20
//   - IdleConnTimeout: 空闲连接回收时间 90s
//
// Client.Timeout 默认 5min（可通过环境变量 HTTP_CLIENT_TIMEOUT 配置，如 30m），
// 因为 LLM 流式响应的总传输时长可能很长。
//
// CheckRedirect 禁止跟随重定向：Endpoint baseURL 经 urlguard 校验后，若上游返回
// 3xx 跳到内网/云元数据地址，默认客户端会跟随并把响应体回传给调用方，绕过 SSRF 防护；
// 跨域重定向还会把自定义鉴权头（如 X-Api-Key）带到新目标。
func InitHTTPClient() {
	subscriptionClient = nil
	client = &http.Client{
		Timeout: config.HTTPClientTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   constant.HTTPDialTimeout,
				KeepAlive: constant.HTTPKeepAlive,
			}).DialContext,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:   constant.HTTPTLSHandshakeTimeout,
			ResponseHeaderTimeout: constant.HTTPResponseHeaderTimeout,
			MaxIdleConns:          constant.HTTPMaxIdleConns,
			MaxIdleConnsPerHost:   constant.HTTPMaxIdleConnsPerHost,
			IdleConnTimeout:       constant.HTTPIdleConnTimeout,
			ForceAttemptHTTP2:     true,
		},
	}

	logger.Logger().Info("[HTTPClient] Initialized upstream HTTP client",
		zap.Duration("timeout", config.HTTPClientTimeout),
		zap.Int("maxIdleConns", constant.HTTPMaxIdleConns),
		zap.Int("maxIdleConnsPerHost", constant.HTTPMaxIdleConnsPerHost),
	)
}
