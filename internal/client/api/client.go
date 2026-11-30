// Package api 提供 aris 客户端访问服务端控制面端点的 HTTP 客户端。
package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Client 控制面客户端（health / client check）
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// New 构造控制面客户端；hc 为 nil 或超时为 0 时使用默认超时
func New(baseURL, apiKey string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: arisClientHTTPTimeout}
	} else if hc.Timeout == 0 {
		clone := *hc
		clone.Timeout = arisClientHTTPTimeout
		hc = &clone
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, http: hc}
}

// CheckHealth 请求 GET {base}/health，返回 RTT；非 2xx 视为失败
func (c *Client) CheckHealth(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	resp, err := c.get(ctx, constant.RoutePathHealth, actionHealthCheck, false)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close() //nolint:errcheck // best-effort close
	return time.Since(start), nil
}

// clientModelsList 客户端模型分发接口响应信封（仅客户端内部消费）
type clientModelsList struct {
	Models []ClientModel `json:"models"`
}

// ClientModel 服务端返回的启用模型条目
type ClientModel struct {
	Alias            string   `json:"alias"`
	UpstreamModel    string   `json:"upstreamModel"`
	ContextLength    int      `json:"contextLength"`
	MaxOutputTokens  int      `json:"maxOutputTokens"`
	Capabilities     []string `json:"capabilities"`
	ReasoningEfforts []string `json:"reasoningEfforts"` // 推理强度档位（枚举序）；空表示服务端未配置
	// Cost 基础档单价；nil 表示未计价，由各写入目标决定省略（OpenCode）还是回落零值（Pi 要求 cost）
	Cost *ClientModelCost `json:"cost"`
}

// ClientModelCost 服务端下发的基础档单价（USD/1M tokens）；未计价时该字段整体缺省
type ClientModelCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// ListModels 拉取服务端启用模型列表（GET /api/cli/v1/model/list，API Key 鉴权）
func (c *Client) ListModels(ctx context.Context) ([]ClientModel, error) {
	resp, err := c.get(ctx, constant.ClientModelsListPath, actionListModels, true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close
	data, err := io.ReadAll(io.LimitReader(resp.Body, clientModelsListMaxBodyBytes))
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrProxySend, err, "read list models response")
	}
	var rsp clientModelsList
	if err := sonic.Unmarshal(data, &rsp); err != nil {
		return nil, ierr.Wrap(ierr.ErrBadRequest, err, "decode list models response")
	}
	return rsp.Models, nil
}

// CheckAPIKey 请求 GET {base}/api/cli/v1/aris/client/check 校验 API Key；2xx 视为有效
func (c *Client) CheckAPIKey(ctx context.Context) error {
	resp, err := c.get(ctx, constant.ArisClientCheckPath, actionCheckAPIKey, true)
	if err != nil {
		return err
	}
	_ = resp.Body.Close() //nolint:errcheck // best-effort close
	return nil
}

// get 发起 GET {base}{path}；withKey 时携带 Bearer API Key。
// 非 2xx 关闭响应体并返回「<action> rejected」错误，成功时由调用方关闭响应体。
func (c *Client) get(ctx context.Context, path, action string, withKey bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, http.NoBody)
	if err != nil {
		return nil, ierr.Wrapf(ierr.ErrBadRequest, err, "create %s request", action)
	}
	if withKey {
		req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ierr.Wrapf(ierr.ErrProxySend, err, "send %s request", action)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_ = resp.Body.Close() //nolint:errcheck // best-effort close
		return nil, ierr.Newf(ierr.ErrBadRequest, "%s rejected with status %d", action, resp.StatusCode)
	}
	return resp, nil
}
