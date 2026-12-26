// Package api 提供 aris 客户端访问服务端控制面端点的 HTTP 客户端。
package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/client/i18n"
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
	} else if hc.Timeout == unsetTimeout {
		clone := *hc
		clone.Timeout = arisClientHTTPTimeout
		hc = &clone
	}
	return &Client{baseURL: strings.TrimRight(baseURL, pathSeparator), apiKey: apiKey, http: hc}
}

// CheckHealth 请求 GET {base}/health，返回 RTT；非 2xx 视为失败
func (c *Client) CheckHealth(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	resp, err := c.get(ctx, constant.RoutePathHealth, requestAction{en: actionHealthCheck, zh: healthCheckZH}, false)
	if err != nil {
		return unavailableLatency, err
	}
	_ = resp.Body.Close() //nolint:errcheck // best-effort close
	return time.Since(start), nil
}

// clientModelsList 客户端模型分发接口响应信封（仅客户端内部消费）
type clientModelsList struct {
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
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
	resp, err := c.get(ctx, constant.ClientModelsListPath, requestAction{en: actionListModels, zh: listModelsZH}, true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // best-effort close
	traceID := responseTraceID(resp.Header)
	data, err := io.ReadAll(io.LimitReader(resp.Body, clientModelsListMaxBodyBytes))
	if err != nil {
		return nil, &RequestError{diagnostic: ierr.ErrProxySend, message: i18n.Text(readModelsEN, readModelsZH), traceID: traceID}
	}
	var rsp clientModelsList
	if err := sonic.Unmarshal(data, &rsp); err != nil {
		return nil, &RequestError{diagnostic: ierr.ErrBadRequest, message: i18n.Text(decodeModelsEN, decodeModelsZH), traceID: traceID}
	}
	if rsp.Error != nil {
		return nil, &RequestError{
			diagnostic: agentBusinessError(rsp.Error.Code),
			message:    i18n.Text(listRejectedEN, listRejectedZH),
			traceID:    traceID,
		}
	}
	return rsp.Models, nil
}

// CheckAPIKey 请求 GET {base}/api/cli/v1/aris/client/check 校验 API Key；2xx 视为有效
func (c *Client) CheckAPIKey(ctx context.Context) error {
	resp, err := c.get(ctx, constant.ArisClientCheckPath, requestAction{en: actionCheckAPIKey, zh: checkKeyZH}, true)
	if err != nil {
		return err
	}
	_ = resp.Body.Close() //nolint:errcheck // best-effort close
	return nil
}

// get 发起 GET {base}{path}；withKey 时携带 Bearer API Key。
// 非 2xx 关闭响应体并返回「<action> rejected」错误，成功时由调用方关闭响应体。
func (c *Client) get(ctx context.Context, path string, action requestAction, withKey bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, http.NoBody)
	if err != nil {
		return nil, action.failure(ierr.ErrBadRequest, createRequestEN, createRequestZH)
	}
	if withKey {
		req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, action.failure(ierr.ErrProxySend, sendRequestEN, sendRequestZH)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		traceID := responseTraceID(resp.Header)
		_ = resp.Body.Close() //nolint:errcheck // best-effort close
		return nil, &RequestError{
			traceID:    traceID,
			diagnostic: ierr.Newf(ierr.ErrBadRequest, rejectedEN, action.en, resp.StatusCode),
			message:    fmt.Sprintf(i18n.Text(rejectedEN, rejectedZH), i18n.Text(action.en, action.zh), resp.StatusCode),
		}
	}
	return resp, nil
}

type requestAction struct{ en, zh string }

// 请求失败只保留本地动作和 HTTP 状态；底层 url.Error 可能携带凭据、参数或服务端内容。
func (a requestAction) failure(kind *ierr.InternalError, en, zh string) error {
	return &RequestError{
		diagnostic: ierr.Newf(kind, en, a.en),
		message:    fmt.Sprintf(i18n.Text(en, zh), i18n.Text(a.en, a.zh)),
	}
}

// RequestError 只展示本地化的请求动作和状态码；解包得到机读诊断。
type RequestError struct {
	diagnostic error
	message    string
	traceID    string
}

func (e *RequestError) Error() string { return e.message }
func (e *RequestError) Unwrap() error { return e.diagnostic }

// Diagnostic 返回 status --json 使用的稳定诊断，不携带展示语言。
func Diagnostic(err error) string {
	var request *RequestError
	if errors.As(err, &request) {
		return request.diagnostic.Error()
	}
	return ierr.ErrProxySend.Error()
}
