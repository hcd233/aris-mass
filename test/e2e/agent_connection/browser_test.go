package agentconnection_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const agentExport = "../../../web/out"

func browserStack(t *testing.T) *agentStack {
	t.Helper()
	if _, err := os.Stat(agentExport + "/agent/connections/index.html"); os.IsNotExist(err) {
		t.Skip("缺少 web/out，请先导出连接页")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("浏览器验收需要 Node.js")
	}
	return startAgentStack(t, "codex")
}

//nolint:paralleltest // 两套 API 构造测试签名器时临时使用全局配置。
func TestAgentBrowserModels(t *testing.T) {
	s := browserStack(t)
	s.enableModels(t)
	s.runBrowser(t, "models")
	calls := s.prompts(t)
	if len(calls) != 6 {
		t.Fatal("两种工具应各收到三次提问", len(calls))
	}
	checkModelCalls(t, "codex", calls[:3])
	checkModelCalls(t, "pi", calls[3:])
}

//nolint:paralleltest // 两套 API 构造测试签名器时临时使用全局配置。
func TestAgentBrowserResume(t *testing.T) {
	s := browserStack(t)
	s.runBrowser(t, "resume")
	calls := s.prompts(t)
	for _, harness := range []string{"codex", "pi"} {
		texts := []string{"重连为什么会丢消息？", "断网期间还能接着读吗？", "新会话第一问", "新会话第二问", "归档时继续生成", "停机后不要重发"}
		if len(calls) < len(texts) {
			t.Fatal("本机提问缺失", harness, calls)
		}
		created := calls[2].ID
		if created == "" || created == "s01" {
			t.Fatal("新会话未分配独立 ID", harness, calls)
		}
		for i, text := range texts {
			id := "s01"
			if i == 2 || i == 3 {
				id = created
			}
			if calls[i] != (nativePrompt{Harness: harness, ID: id, Text: text}) {
				t.Fatal("本机收到了重复或错位的提问", harness, calls)
			}
		}
		calls = calls[len(texts):]
	}
	if len(calls) != 0 {
		t.Fatal("发生额外的本机调用", calls)
	}
}

func (s *agentStack) browserServer(t *testing.T) *httptest.Server {
	t.Helper()
	static := http.StripPrefix("/web", http.FileServer(http.Dir(agentExport)))
	a, err := url.Parse(s.a.url)
	if err != nil {
		t.Fatal(err)
	}
	b, err := url.Parse(s.b.url)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			// 写入由 A 受理，网页经过 B 查询和回放。JWT 由页面自行发送。
			if r.In.Method == http.MethodPost {
				r.SetURL(a)
			} else {
				r.SetURL(b)
			}
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path := r.URL.Path; {
		case strings.HasPrefix(path, "/web/"):
			static.ServeHTTP(w, r)
		case path == "/api/web/v1/user/current", path == "/api/web/v1/demo/status", strings.HasPrefix(path, webAgentPath+"/"):
			proxy.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func browserEnv(t *testing.T) []string {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	browsers := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if browsers == "" {
		browsers = filepath.Join(cache, "ms-playwright")
	}
	return []string{
		"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "NODE_PATH=" + os.Getenv("NODE_PATH"),
		"PLAYWRIGHT_BROWSERS_PATH=" + browsers,
	}
}

func (s *agentStack) runBrowser(t *testing.T, scenario string) {
	t.Helper()
	server := s.browserServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	var output bytes.Buffer
	cmd := exec.CommandContext(ctx, "node", "browser.cjs")
	cmd.Env, cmd.Stderr = browserEnv(t), &output
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
		t.Log(output.String())
	}()
	// 控制命令仅通过父子进程管道传递，网页没有 CLI 控制端点或设备凭据。
	initial := map[string]string{
		"scenario": scenario,
		"origin":   server.URL, "home": s.home, "owner": s.a.jwt, "other": agentJWT(t, 2, time.Hour),
	}
	if _, err := fmt.Fprintln(in, string(agentJSON(t, initial))); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(out)
	var release func()
	for scanner.Scan() {
		var reply any = true
		op, id, _ := strings.Cut(scanner.Text(), " ")
		switch op {
		case "hold":
			release = s.hold()
			t.Cleanup(release)
		case "release":
			release()
		case "disconnect":
			server.CloseClientConnections()
		case "start", "stop", "status":
			reply = s.run(t, op)
		case "calls":
			reply = s.prompts(t)
		case "expire":
			n, err := s.client.Del(ctx, dispatchPrefix+"task:"+id, dispatchPrefix+"events:"+id).Result()
			if err != nil || n != 2 {
				t.Fatal("回放尚未写入", n, err)
			}
		default:
			t.Fatal("未识别的浏览器信号", op)
		}
		if _, err := fmt.Fprintln(in, string(agentJSON(t, reply))); err != nil {
			t.Fatal(err)
		}
	}
	err = cmd.Wait()
	if scanner.Err() != nil {
		t.Fatal(scanner.Err())
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 77 {
		t.Skip("缺少浏览器依赖", output.String())
	}
	if err != nil {
		t.Fatal("浏览器验收失败", err, ctx.Err())
	}
}
