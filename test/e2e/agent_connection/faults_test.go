package agentconnection_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

// 只对已由 API 成功处理的请求注入一次断链。原生进程的两次等待将 3、4、5 分开提交。
type agentFaults struct {
	mu            sync.Mutex
	first, second chan struct{}
	confirmed     chan struct{}
	lost          string
	receipts      map[string][]string
}

func (f *agentFaults) hold() func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	first := make(chan struct{})
	f.first = first
	return sync.OnceFunc(func() { close(first) })
}

func (f *agentFaults) drop(lost string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.second = make(chan struct{})
	f.confirmed = make(chan struct{})
	f.lost = lost
	f.receipts = map[string][]string{}
}

func (f *agentFaults) wait(r *http.Request) {
	f.mu.Lock()
	gate := f.first
	if r.URL.Path == "/second" {
		gate = f.second
	} else {
		// 每次 hold 只暂停第一轮生成，允许另一会话并行完成。
		f.first = nil
	}
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-r.Context().Done():
		}
	}
}

func (s *agentStack) handler(t *testing.T) http.Handler {
	t.Helper()
	a, err := url.Parse(s.a.url)
	if err != nil {
		t.Fatal(err)
	}
	b, err := url.Parse(s.b.url)
	if err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/first" || path == "/second" {
			s.wait(r)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		dst := a
		name := ""
		var raw []byte
		if r.Method == http.MethodPost {
			data, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				return
			}
			raw = data
			r.Body = io.NopCloser(bytes.NewReader(data))
			switch path {
			case webAgentPath + "/task":
				name = "submitResponse"
			case cliAgentPath + "/poll":
				dst, name = b, "pollResponse"
			case cliAgentPath + "/event":
				var in wire.EventInput
				if sonic.Unmarshal(raw, &in) != nil || len(in.Events) == 0 {
					http.Error(w, "event", http.StatusBadRequest)
					return
				}
				if in.Events[0].Seq >= 4 {
					dst = b
				}
				name = "ack" + strconv.FormatInt(in.Events[len(in.Events)-1].Seq, 10)
			}
		}
		proxy := httputil.ReverseProxy{
			FlushInterval: -1,
			Rewrite: func(r *httputil.ProxyRequest) {
				r.SetURL(dst)
				r.Out.Header.Set("Accept-Encoding", "identity")
			},
			ModifyResponse: func(resp *http.Response) error { return s.response(resp, name, raw) },
		}
		proxy.ServeHTTP(w, r)
	})
}

func (f *agentFaults) response(resp *http.Response, name string, raw []byte) error {
	if name == "" || resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return err
	}
	if f.discard(name, raw, body) {
		panic(http.ErrAbortHandler)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return nil
}

func (f *agentFaults) discard(name string, raw, body []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lost == "" {
		return false
	}
	switch name {
	case "submitResponse", "pollResponse":
		if _, err := sonic.Get(body, "task", "taskId"); err != nil {
			return false
		}
	default:
		var result wire.EventResult
		if sonic.Unmarshal(body, &result) != nil || name != "ack"+strconv.FormatInt(result.AckSeq, 10) {
			return false
		}
	}
	f.receipts[name] = append(f.receipts[name], string(raw))
	eligible := name == "submitResponse" || name == "pollResponse" || name == "ack4"
	if eligible && (f.lost == name || f.lost == "allThree") && len(f.receipts[name]) == 1 {
		return true
	}
	if name == "ack4" && f.second != nil {
		close(f.second)
		f.second = nil
	}
	if name == "ack5" && len(f.receipts[name]) == 1 {
		close(f.confirmed)
	}
	return false
}

func (s *agentStack) submit(t *testing.T, in wire.TaskInput, lost bool) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+webAgentPath+"/task", bytes.NewReader(agentJSON(t, in)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.a.jwt)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.a.http.Do(req)
	if err != nil {
		if lost && errors.Is(err, io.EOF) {
			return
		}
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if lost {
		t.Fatal("未切断提交回执")
	}
	result := agentSuccess[wire.TaskResult](t, agentHTTPResult{Header: resp.Header, StatusCode: resp.StatusCode, Body: resp.Body})
	if result.Task == nil || result.Task.TaskID != in.TaskID {
		t.Fatal("受理错误", result.Task)
	}
}

func (f *agentFaults) checkFaults(t *testing.T, lost string) {
	t.Helper()
	// 读者能看到 Redis 的终态时，事件请求的 HTTP 回执可能尚未经过代理。
	select {
	case <-f.confirmed:
	case <-time.After(5 * time.Second):
		t.Fatal("终态未得到确认")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range []string{"submitResponse", "pollResponse", "ack3", "ack4", "ack5"} {
		want := 1
		if (name == "pollResponse" || name == "ack4") && (lost == name || lost == "allThree") {
			want = 2
		}
		got := f.receipts[name]
		if len(got) != want || got[0] != got[want-1] {
			t.Fatalf("%s 的成功写入次数为 %d，预期 %d 且每次请求相同", name, len(got), want)
		}
	}
}
