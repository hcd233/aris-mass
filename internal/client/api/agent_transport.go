package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
)

// AgentClient 将设备凭据限定在当前服务的五个出站操作内。
type AgentClient struct {
	base   *Client
	poll   *http.Client
	device string
}

// 先识别业务错误，并区分合法的 task:null、committed:false 与字段缺失。
type agentEnvelope struct {
	Error     *model.Error           `json:"error"`
	Task      sonic.NoCopyRawMessage `json:"task"`
	Committed *bool                  `json:"committed"`
}

// NewAgentClient 固定本次启动的地址和身份，长轮询与普通请求使用独立的超时。
func NewAgentClient(host, key string, device [agentDeviceBytes]byte) (*AgentClient, error) {
	u, err := AgentOrigin(host, key)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// 默认代理对 localhost 的豁免区分大小写，回环 HTTP 必须绕过环境代理。
	if u.Scheme == constant.HTTPSchemeHTTP {
		client.Transport = &http.Transport{
			Proxy: nil, DialContext: dialAgentLoopback, IdleConnTimeout: constant.HTTPIdleConnTimeout,
		}
	}
	base := New(strings.TrimSpace(host), key, client)
	poll := *base.http
	poll.Timeout = agentPollTimeout
	return &AgentClient{
		base: base, poll: &poll, device: base64.RawURLEncoding.EncodeToString(device[:]),
	}, nil
}

// AgentOrigin 与出站请求共用配置校验，供启动提示显示，不返回路径或凭据。
func AgentOrigin(host, key string) (*url.URL, error) {
	host = strings.TrimSpace(host)
	u, err := url.Parse(host)
	if err != nil || strings.ContainsAny(host, agentURLSuffixes) || !validAgentHost(u) {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidAgentOriginEN, invalidAgentOriginZH))
	}
	if strings.TrimSpace(key) == emptyField || strings.IndexFunc(key, unicode.IsControl) >= firstByteIndex {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidAgentKeyEN, invalidAgentKeyZH))
	}

	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

func validAgentHost(u *url.URL) bool {
	if u.Hostname() == emptyField || u.User != nil {
		return false
	}
	if u.Scheme == constant.HTTPSchemeHTTPS {
		return true
	}
	isLoopback := strings.EqualFold(u.Hostname(), constant.HostnameLocalhost) || net.ParseIP(u.Hostname()).IsLoopback()
	return u.Scheme == constant.HTTPSchemeHTTP && isLoopback
}

// 按字面 IP 拨号，localhost 不经 DNS，IPv4 未监听时再试 IPv6。
func dialAgentLoopback(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	if net.ParseIP(host).IsLoopback() {
		return dialer.DialContext(ctx, network, address)
	}
	if !strings.EqualFold(host, constant.HostnameLocalhost) {
		return nil, ierr.ErrValidation
	}
	conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(agentIPv4Loopback, port))
	if err == nil {
		return conn, nil
	}
	return dialer.DialContext(ctx, network, net.JoinHostPort(net.IPv6loopback.String(), port))
}

// IsAgentRetryable 只对瞬态传输故障和限流退避，批次或事件冲突交给调用方按操作处理。
func IsAgentRetryable(err error) bool {
	return errors.Is(err, ierr.ErrProxySend) || errors.Is(err, ierr.ErrTooManyRequests)
}

func postAgent[O, I any](
	ctx context.Context,
	c *AgentClient,
	path string,
	in I,
) (out O, traceID string, err error) {
	var zero O
	data, err := sonic.Marshal(in)
	if err != nil {
		return zero, emptyField, ierr.ErrDTOMarshal
	}
	body, traceID, err := c.post(ctx, path, data)
	if err != nil {
		return zero, traceID, err
	}
	var envelope agentEnvelope
	if !utf8.Valid(body) || sonic.Unmarshal(body, &envelope) != nil {
		return zero, traceID, ierr.ErrProxyResponse
	}
	if envelope.Error != nil {
		return zero, traceID, agentBusinessError(envelope.Error.Code)
	}
	if path == constant.ArisClientAgentPollPath && envelope.Task == nil ||
		path == constant.ArisClientAgentReportPath && envelope.Committed == nil {
		return zero, traceID, ierr.ErrProxyResponse
	}
	if agentJSON.Unmarshal(body, &out) != nil {
		return zero, traceID, ierr.ErrProxyResponse
	}
	return out, traceID, nil
}

var agentJSON = sonic.Config{
	DisallowUnknownFields: true, CaseSensitive: true, ValidateString: true, UseUnicodeErrors: true,
}.Froze()

func (c *AgentClient) post(
	ctx context.Context,
	path string,
	data []byte,
) (body []byte, traceID string, err error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.base.baseURL+path,
		bytes.NewReader(data),
	)
	if err != nil {
		return nil, emptyField, ierr.ErrProxyRequest
	}
	req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+c.base.apiKey)
	req.Header.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	req.Header.Set(agentDeviceHeader, c.device)
	client := c.base.http
	if path == constant.ArisClientAgentPollPath {
		client = c.poll
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, emptyField, agentTransportError(ctx)
	}
	traceID = responseTraceID(resp.Header)
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // 已读取或明确拒绝响应
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, traceID, agentHTTPError(resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, agentMaxResponseBytes+overflowProbeBytes))
	if err != nil {
		return nil, traceID, agentTransportError(ctx)
	}
	if len(body) > agentMaxResponseBytes {
		return nil, traceID, ierr.ErrProxyResponse
	}
	return body, traceID, nil
}

// 不透传可能包含 URL、响应正文或远端错误消息的原始错误。
func agentTransportError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return ierr.ErrProxySend
}

func agentHTTPError(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return ierr.ErrUnauthorized
	case http.StatusForbidden:
		return ierr.ErrNoPermission
	case http.StatusTooManyRequests:
		return ierr.ErrTooManyRequests
	case http.StatusRequestTimeout:
		return ierr.ErrProxySend
	}
	if status >= http.StatusInternalServerError {
		return ierr.ErrProxySend
	}
	return ierr.Newf(ierr.ErrBadRequest, i18n.Text(agentRejectedEN, agentRejectedZH), status)
}

func agentBusinessError(code int) error {
	switch code {
	case constant.BizErrorCodeUnauthorized:
		return ierr.ErrUnauthorized
	case constant.BizErrorCodeNoPermission:
		return ierr.ErrNoPermission
	case constant.BizErrorCodeDataNotExists:
		return ierr.ErrDataNotExists
	case constant.BizErrorCodeDataExists:
		return ierr.ErrDataExists
	case constant.BizErrorCodeTooManyRequests:
		return ierr.ErrTooManyRequests
	case constant.BizErrorCodeBadRequest:
		return ierr.ErrBadRequest
	case constant.BizErrorCodeResourceLocked:
		return ierr.ErrResourceLocked
	case constant.BizErrorCodeInternal:
		return ierr.ErrProxySend
	default:
		return ierr.ErrProxyResponse
	}
}
