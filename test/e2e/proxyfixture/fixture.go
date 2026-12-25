// Package proxyfixture 为 fallback 与 playground 建立临时路由，按依赖逆序清理。
package proxyfixture

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/dto"
)

const web = "/api/web/v1/"

type Client struct {
	BaseURL string
	Token   string
}

// 管理端失败也返回 200。解码错误可能包含原始密钥，不能打印响应或解码错误文本。
func (c Client) request(t *testing.T, method, path string, body, out any, wantCode int, pending *bool) {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != nil {
		data, err := sonic.Marshal(body)
		if err != nil {
			t.Fatalf("encode %s request: %T", path, err)
		}
		reader = bytes.NewReader(data)
	}
	ctx := t.Context()
	if ctx.Err() != nil { // t.Cleanup 开始前测试上下文已取消，清理仍受客户端超时约束。
		ctx = context.WithoutCancel(ctx)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		t.Fatalf("build %s request: %T", path, err)
	}
	req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+c.Token)
	if body != nil {
		req.Header.Set(constant.HTTPHeaderContentType, constant.HTTPContentTypeJSON)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if pending != nil {
		*pending = true
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("send %s %s: %T", method, path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close %s response: %T", path, err)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		if pending != nil && resp.StatusCode < http.StatusInternalServerError {
			*pending = false
		}
		t.Fatalf("%s %s status=%d", method, path, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s response: %T", path, err)
	}
	checkResponse(t, method, path, data, out, wantCode, pending)
}

func checkResponse(t *testing.T, method, path string, data []byte, out any, wantCode int, pending *bool) {
	t.Helper()
	var rsp *dto.CommonRsp
	if err := sonic.Unmarshal(data, &rsp); err != nil || rsp == nil {
		t.Fatalf("invalid %s response", path)
	}
	if rsp.Error != nil {
		if pending != nil {
			*pending = false
		}
		if wantCode == 0 || rsp.Error.Code != wantCode {
			t.Fatalf("%s %s business error %d", method, path, rsp.Error.Code)
		}
		return
	}
	if wantCode != 0 {
		t.Fatalf("%s succeeded, want business error %d", path, wantCode)
	}
	if out != nil {
		if err := sonic.Unmarshal(data, out); err != nil {
			t.Fatalf("decode %s response: %T", path, err)
		}
	}
}

func (c Client) Get(t *testing.T, path string, out any) {
	t.Helper()
	c.request(t, http.MethodGet, web+path, nil, out, 0, nil)
}

func (c Client) remove(t *testing.T, resource string, id uint) {
	t.Helper()
	if id == 0 {
		t.Fatalf("refusing to delete %s with zero id", resource)
	}
	path := fmt.Sprintf("%s%s?id=%d", web, resource, id)
	c.request(t, http.MethodDelete, path, nil, nil, 0, nil)
}

// 创建前排除同名存量。只在请求已发送且未明确拒绝时补偿；响应中断也会进入清理。
func (c Client) create(t *testing.T, resource string, body, out any, lookup func() uint) *uint {
	t.Helper()
	if lookup() != 0 {
		t.Fatalf("refusing to reuse existing %s", resource)
	}
	var pending bool
	var id uint
	t.Cleanup(func() {
		if !pending {
			return
		}
		if id == 0 {
			id = lookup()
		}
		if id != 0 {
			c.remove(t, resource, id)
		}
	})
	c.request(t, http.MethodPost, web+resource, body, out, 0, &pending)
	if out == nil {
		id = lookup()
		if id == 0 {
			t.Fatalf("created %s not found", resource)
		}
	}
	return &id
}

func (c Client) endpointID(t *testing.T, name string) uint {
	t.Helper()
	var options dto.ListEndpointOptionsRsp
	c.Get(t, "upstream/endpoint-options?page=1&pageSize=100&query="+url.QueryEscape(name), &options)
	if options.PageInfo == nil || options.PageInfo.Total != int64(len(options.Items)) {
		t.Fatalf("incomplete endpoint search for %q", name)
	}
	matches := lo.Filter(options.Items, func(item dto.EndpointOption, _ int) bool { return item.Name == name })
	if len(matches) == 0 {
		return 0
	}
	if len(matches) != 1 || matches[0].ID == 0 {
		t.Fatalf("expected exactly one endpoint with a valid id for %q", name)
	}
	return matches[0].ID
}

type Route struct {
	Alias       string
	Upstream    *httptest.Server
	Priority    int
	OwnerUserID *uint
}

// CreateRoute 的两次 POST 均返回 EmptyRsp；必须按本次生成的唯一名称和端点反查。
func (c Client) CreateRoute(t *testing.T, route Route) {
	t.Helper()
	name := fmt.Sprintf("ep-%s-%d", route.Alias, route.Priority)
	base := route.Upstream.URL
	// 正常服务禁止回环上游。隔离环境可指定将同端口转发至测试进程的受控入口。
	if host := os.Getenv("E2E_UPSTREAM_HOST"); host != "" {
		_, port, err := net.SplitHostPort(route.Upstream.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		base = "http://" + net.JoinHostPort(host, port)
	}
	endpoint := dto.CreateEndpointReqBody{
		Name: name, OwnerUserID: route.OwnerUserID, OpenaiBaseURL: &base,
		APIKey: "sk-e2e", SupportOpenAIChatCompletion: lo.ToPtr(true),
	}
	endpointID := *c.create(t, "endpoint", endpoint, nil, func() uint { return c.endpointID(t, name) })

	model := dto.CreateModelReqBody{
		Alias: route.Alias, UpstreamModel: "e2e-upstream", EndpointID: endpointID,
		Priority: route.Priority, Weight: 1,
	}
	c.create(t, "model", model, nil, func() uint { return c.modelID(t, route.Alias, endpointID) })
}

func (c Client) modelID(t *testing.T, alias string, endpointID uint) uint {
	t.Helper()
	path := fmt.Sprintf("model/list?page=1&pageSize=100&endpointID=%d&query=%s", endpointID, url.QueryEscape(alias))
	var models dto.ListModelsRsp
	c.Get(t, path, &models)
	if models.PageInfo == nil || models.PageInfo.Total != int64(len(models.Items)) {
		t.Fatalf("incomplete model search for %q", alias)
	}
	matches := lo.Filter(models.Items, func(item *dto.ModelListItem, _ int) bool {
		if item == nil || item.Endpoint == nil {
			return false
		}
		return item.Alias == alias && item.Endpoint.ID == endpointID
	})
	if len(matches) == 0 {
		return 0
	}
	if len(matches) != 1 || matches[0].ID == 0 {
		t.Fatalf("expected one model with alias %q at endpoint %d", alias, endpointID)
	}
	return matches[0].ID
}

// CreateAPIKey 只有签发时可以取到明文；先登记按 ID 吊销，再检查明文。
func (c Client) CreateAPIKey(t *testing.T, name string) string {
	t.Helper()
	var rsp dto.CreateAPIKeyRsp
	id := c.create(t, "apikey", dto.CreateAPIKeyReqBody{Name: name}, &rsp, func() uint { return c.keyID(t, name) })
	if rsp.Key == nil || rsp.Key.ID == 0 {
		t.Fatal("missing created api key id")
	}
	if rsp.Key.Name != name {
		t.Fatal("unexpected created api key name")
	}
	*id = rsp.Key.ID
	if rsp.Key.Key == "" {
		t.Fatal("missing created api key secret")
	}
	return rsp.Key.Key
}

func (c Client) keyID(t *testing.T, name string) uint {
	t.Helper()
	var keys dto.ListAPIKeysRsp
	c.Get(t, "apikey/list?scope=mine&page=1&pageSize=100&query="+url.QueryEscape(name), &keys)
	if keys.PageInfo == nil || keys.PageInfo.Total != int64(len(keys.Keys)) {
		t.Fatal("incomplete api key search during cleanup")
	}
	matches := lo.Filter(keys.Keys, func(k *dto.APIKeyItem, _ int) bool { return k != nil && k.Name == name })
	if len(matches) == 0 {
		return 0
	}
	if len(matches) != 1 || matches[0].ID == 0 {
		t.Fatal("cannot identify a unique api key to revoke")
	}
	return matches[0].ID
}

func (c Client) Chat(t *testing.T, path, alias, wantID string, wantCode int) {
	t.Helper()
	body := map[string]any{
		"model": alias, "stream": false,
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	}
	var reply struct {
		ID string `json:"id"`
	}
	c.request(t, http.MethodPost, path, body, &reply, wantCode, nil)
	if wantCode == 0 && reply.ID != wantID {
		t.Fatalf("unexpected completion from %s, want id %q", path, wantID)
	}
}
