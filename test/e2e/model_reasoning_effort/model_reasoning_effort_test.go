// Package model_reasoning_effort 验证模型推理强度（reasoningEfforts）配置的管理 API 全链路行为。
//
// 需求背景（feature/model-reasoning-effort）：
//   - models 表新增 reasoning_efforts 列（推理强度档位集合，serializer:json，默认 []）；
//   - 管理 API create / list / update 对 reasoningEfforts 做全链路 round-trip，按枚举序去重；
//   - 未知档位必须被业务层拒绝；models.dev 规格导入返回 reasoningEfforts。
//
// 环境变量：
//   - BASE_URL   API 根地址（必填）
//   - JWT_TOKEN  管理员 JWT（必填）
package model_reasoning_effort

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

const e2eHTTPTimeout = 30 * time.Second

type bizError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

type modelItem struct {
	ID               uint     `json:"id"`
	Alias            string   `json:"alias"`
	ReasoningEfforts []string `json:"reasoningEfforts"`
}

type listUpstreamRsp struct {
	Groups []struct {
		Endpoint struct {
			ID uint `json:"id"`
		} `json:"endpoint"`
		Models []modelItem `json:"models"`
	} `json:"groups"`
	Error *bizError `json:"error,omitempty"`
}

type commandRsp struct {
	Error *bizError `json:"error,omitempty"`
}

type prefillRsp struct {
	Found            bool      `json:"found"`
	ReasoningEfforts []string  `json:"reasoningEfforts"`
	Error            *bizError `json:"error,omitempty"`
}

type env struct {
	t       *testing.T
	baseURL string
	jwt     string
	client  *http.Client
}

func newEnv(t *testing.T) *env {
	t.Helper()
	baseURL, jwt := os.Getenv("BASE_URL"), os.Getenv("JWT_TOKEN")
	if baseURL == "" || jwt == "" {
		t.Skip("BASE_URL and JWT_TOKEN are required for e2e test")
	}
	return &env{t: t, baseURL: strings.TrimRight(baseURL, "/"), jwt: jwt, client: &http.Client{Timeout: e2eHTTPTimeout}}
}

// do 发出请求并把响应解码到 out，非 200 直接失败；返回 traceID 便于排障。
func (e *env) do(method, path string, body map[string]any, out any) string {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := sonic.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, e.baseURL+path, reader)
	if err != nil {
		e.t.Fatalf("build request: %v", err)
	}
	req.Header.Set(constant.HTTPHeaderAuthorization, constant.HTTPAuthBearerPrefix+e.jwt)
	if body != nil {
		req.Header.Set("Content-Type", constant.HTTPContentTypeJSON)
	}
	rsp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = rsp.Body.Close() }()
	raw, err := io.ReadAll(rsp.Body)
	if err != nil {
		e.t.Fatalf("read body: %v", err)
	}
	traceID := rsp.Header.Get(constant.HTTPHeaderTraceID)
	if rsp.StatusCode != http.StatusOK {
		e.t.Fatalf("%s %s status=%d traceID=%s body=%s", method, path, rsp.StatusCode, traceID, raw)
	}
	if err := sonic.Unmarshal(raw, out); err != nil {
		e.t.Fatalf("unmarshal %s: %v body=%s", path, err, raw)
	}
	return traceID
}

func (e *env) listUpstream(query string) listUpstreamRsp {
	e.t.Helper()
	var rsp listUpstreamRsp
	traceID := e.do(http.MethodGet, "/api/web/v1/upstream/list?page=1&pageSize=50&query="+url.QueryEscape(query), nil, &rsp)
	if rsp.Error != nil {
		e.t.Fatalf("list upstream error: %+v traceID=%s", rsp.Error, traceID)
	}
	return rsp
}

func (e *env) findModel(alias string) *modelItem {
	e.t.Helper()
	for _, g := range e.listUpstream(alias).Groups {
		for i := range g.Models {
			if g.Models[i].Alias == alias {
				return &g.Models[i]
			}
		}
	}
	return nil
}

func (e *env) createModel(alias string, efforts []string) (rsp *commandRsp, traceID string) {
	e.t.Helper()
	groups := e.listUpstream("").Groups
	if len(groups) == 0 {
		e.t.Skip("no endpoint available to attach model")
	}
	rsp = &commandRsp{}
	traceID = e.do(http.MethodPost, "/api/web/v1/model", map[string]any{
		"alias":            alias,
		"upstreamModel":    "e2e-upstream-model",
		"endpointID":       groups[0].Endpoint.ID,
		"reasoningEfforts": efforts,
	}, rsp)
	return rsp, traceID
}

func (e *env) deleteModel(id uint) {
	if id == 0 {
		return
	}
	var rsp commandRsp
	e.do(http.MethodDelete, fmt.Sprintf("/api/web/v1/model?id=%d", id), nil, &rsp)
}

// create（乱序+重复）→ 列表按枚举序去重 → update 为空 → 列表清空
func TestModelReasoningEffort_RoundTrip(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alias := fmt.Sprintf("e2e-effort-roundtrip-%d", time.Now().UnixNano())
	var modelID uint
	defer func() { e.deleteModel(modelID) }()

	rsp, traceID := e.createModel(alias, []string{"max", "low", "none", "low"})
	if rsp.Error != nil {
		t.Fatalf("create model error: %+v traceID=%s", rsp.Error, traceID)
	}
	item := e.findModel(alias)
	if item == nil {
		t.Fatalf("created model %s not found", alias)
	}
	modelID = item.ID
	if want := []string{"none", "low", "max"}; !slices.Equal(item.ReasoningEfforts, want) {
		t.Fatalf("after create reasoningEfforts=%v want %v", item.ReasoningEfforts, want)
	}

	var upd commandRsp
	traceID = e.do(http.MethodPatch, fmt.Sprintf("/api/web/v1/model?id=%d", modelID), map[string]any{"reasoningEfforts": []string{}}, &upd)
	if upd.Error != nil {
		t.Fatalf("update model error: %+v traceID=%s", upd.Error, traceID)
	}
	if got := e.findModel(alias); got == nil || got.ReasoningEfforts == nil || len(got.ReasoningEfforts) != 0 {
		t.Fatalf("after clear reasoningEfforts=%+v want []", got)
	}
}

// 未知档位被业务层拒绝（HTTP 200 + error 负载）
func TestModelReasoningEffort_RejectsUnknown(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	alias := fmt.Sprintf("e2e-effort-bad-%d", time.Now().UnixNano())
	rsp, traceID := e.createModel(alias, []string{"low", "turbo"})
	if rsp.Error == nil {
		if m := e.findModel(alias); m != nil {
			e.deleteModel(m.ID)
		}
		t.Fatalf("unknown reasoning effort must be rejected (traceID=%s)", traceID)
	}
}

// models.dev 规格导入带回推理强度档位（gpt-5 在 models.dev 上声明 effort 档位）
func TestModelReasoningEffort_PrefillFromModelsDev(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var rsp prefillRsp
	traceID := e.do(http.MethodGet, "/api/web/v1/model/spec/prefill?upstreamModel=gpt-5", nil, &rsp)
	if rsp.Error != nil {
		t.Fatalf("prefill error: %+v traceID=%s", rsp.Error, traceID)
	}
	if !rsp.Found {
		t.Skipf("models.dev unreachable or gpt-5 missing (traceID=%s)", traceID)
	}
	if !slices.Contains(rsp.ReasoningEfforts, "high") {
		t.Fatalf("prefill reasoningEfforts=%v want to contain high (traceID=%s)", rsp.ReasoningEfforts, traceID)
	}
}
