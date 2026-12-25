package endpoint_fallback

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/test/e2e/proxyfixture"
)

// t.Fatal 会中止当前测试，子进程同时验证契约失败与清理完成。
func TestProxyFixtureCompensation(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"endpoint", "model", "key", "denied"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), "go", "test", "-count=1", "-run=^TestProxyFixtureLifecycle$", "-v", ".")
			cmd.Env = append(os.Environ(), "PROXY_FIXTURE_TEST_FAULT="+fault)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "cleanup verified") {
				t.Fatal("expected failure with verified cleanup")
			}
			if strings.Contains(string(out), "secret-marker") {
				t.Fatal("key disclosed in failure output")
			}
		})
	}
}

// TestProxyFixtureLifecycle 以真实建数客户端验证 EmptyRsp 反查和清理，首项故意放入干扰数据。
func TestProxyFixtureLifecycle(t *testing.T) {
	t.Parallel()
	fault := os.Getenv("PROXY_FIXTURE_TEST_FAULT")
	var mu sync.Mutex
	var issued, failed bool
	var endpoint dto.CreateEndpointReqBody
	var model dto.CreateModelReqBody
	deleted := []string{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		query := r.URL.Query()
		if r.Method == http.MethodDelete {
			deleted = append(deleted, r.URL.RequestURI())
			_, _ = fmt.Fprint(w, `{}`)
			return
		}
		if fault == "denied" && r.Method == http.MethodPost {
			endpoint.Name = "ep-chat-0" // 拒绝后出现的同名资源不属于本次请求。
			_, _ = fmt.Fprint(w, `{"error":{"code":10004}}`)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/web/v1/endpoint":
			if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&endpoint); err != nil || endpoint.Name == "" {
				t.Error("missing endpoint name")
			}
			if fault == "endpoint" {
				w.Header().Set("Content-Length", "100")
			}
			_, _ = fmt.Fprint(w, `{}`)
		case "GET /api/web/v1/upstream/endpoint-options":
			if endpoint.Name == "" {
				_, _ = fmt.Fprint(w, `{"pageInfo":{"total":0}}`)
				return
			}
			if query.Get("query") != endpoint.Name || query.Get("page") != "1" || query.Get("pageSize") == "" {
				t.Error("invalid endpoint lookup")
			}
			_, _ = fmt.Fprintf(w, `{"items":[{"id":99,"name":"other"},{"id":5,"name":%q}],"pageInfo":{"total":2}}`, endpoint.Name)
		case "POST /api/web/v1/model":
			if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&model); err != nil || model.EndpointID != 5 {
				t.Error("model must use the created endpoint")
			}
			_, _ = fmt.Fprint(w, `{}`)
		case "GET /api/web/v1/model/list":
			if model.EndpointID == 0 {
				_, _ = fmt.Fprint(w, `{"pageInfo":{"total":0}}`)
				return
			}
			if fault == "model" && !failed {
				failed = true
				http.Error(w, "failed", http.StatusBadGateway)
				return
			}
			if query.Get("endpointID") != "5" || query.Get("page") != "1" || query.Get("pageSize") == "" {
				t.Error("invalid model lookup")
			}
			_, _ = fmt.Fprint(w, `{"items":[{"id":98,"alias":"chat","endpoint":{"id":99}},`+
				`{"id":6,"alias":"chat","endpoint":{"id":5}}],"pageInfo":{"total":2}}`)
		case "GET /api/web/v1/apikey/list":
			if issued && query.Get("scope") == "mine" {
				_, _ = fmt.Fprint(w, `{"keys":[{"id":7,"name":"fixture"}],"pageInfo":{"total":1}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"pageInfo":{"total":0}}`)
		case "POST /api/web/v1/apikey":
			issued = true
			if fault == "key" {
				_, _ = fmt.Fprint(w, `{"key":{"key":"secret-marker"`)
				return
			}
			_, _ = fmt.Fprint(w, `{"key":{"id":7,"name":"fixture","key":"issued"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		api.Close()
		want := []string{"/api/web/v1/apikey?id=7", "/api/web/v1/model?id=6", "/api/web/v1/endpoint?id=5"}
		switch fault {
		case "denied":
			want = nil
		case "endpoint":
			want = want[2:]
		case "model":
			want = want[1:]
		}
		if !slices.Equal(deleted, want) {
			t.Errorf("cleanup: got %v, want %v", deleted, want)
			return
		}
		t.Log("cleanup verified")
	})
	admin := proxyfixture.Client{BaseURL: api.URL, Token: "test"}
	admin.CreateRoute(t, proxyfixture.Route{Alias: "chat", Upstream: api})
	if admin.CreateAPIKey(t, "fixture") != "issued" {
		t.Fatal("did not receive the issued api key")
	}
}
