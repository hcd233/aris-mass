package codex

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
)

type clientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type parameters struct {
	ClientInfo     *clientInfo `json:"clientInfo,omitempty"`
	CWD            string      `json:"cwd,omitempty"`
	ModelProviders *[]string   `json:"modelProviders,omitempty"`
	Archived       *bool       `json:"archived,omitempty"`
	SourceKinds    []string    `json:"sourceKinds,omitempty"`
	IncludedIDs    []string    `json:"includedThreadIds,omitempty"`
	Cursor         string      `json:"cursor,omitempty"`
	Limit          int         `json:"limit,omitempty"`
	ThreadID       string      `json:"threadId,omitempty"`
	TurnID         string      `json:"turnId,omitempty"`
	ExcludeTurns   bool        `json:"excludeTurns,omitempty"`
	ItemsView      string      `json:"itemsView,omitempty"`
	SortDirection  string      `json:"sortDirection,omitempty"`
	Name           string      `json:"name,omitempty"`
	Input          []textInput `json:"input,omitempty"`
}

type textInput struct {
	Type         string   `json:"type"`
	Text         string   `json:"text"`
	TextElements []string `json:"text_elements"`
}

type rpcInput struct {
	ID     int        `json:"id,omitempty"`
	Method string     `json:"method"`
	Params parameters `json:"params"`
}

type frame struct {
	ID     sonic.NoCopyRawMessage `json:"id"`
	Method string                 `json:"method"`
	Params sonic.NoCopyRawMessage `json:"params"`
	Result *rpcResult             `json:"result"`
	Error  *rpcError              `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResult struct {
	UserAgent string `json:"userAgent"`
	Config    *struct {
		Provider string `json:"model_provider"`
	} `json:"config"`
	Provider string                 `json:"modelProvider"`
	Thread   thread                 `json:"thread"`
	Turn     turn                   `json:"turn"`
	Data     sonic.NoCopyRawMessage `json:"data"`
	Next     string                 `json:"nextCursor"`
}

type rpc struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	stop     func()
	frames   chan []byte
	early    []frame
	seq      int
	version  string
	provider string
}

func open(ctx context.Context, binary, cwd string) (*rpc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 外层取消后留出发 turn/interrupt 的窗口，子进程卡住写管道也必须回收。
	child, kill := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(2*interruptTimeout, kill) })
	cmd, stdin, stdout, err := native.Start(child, binary, cwd, []string{appServer})
	if err != nil {
		stop()
		kill()
		return nil, err
	}
	r := &rpc{cmd: cmd, stdin: stdin, stdout: stdout, frames: make(chan []byte), stop: func() { stop(); kill() }}
	go r.scan(child)
	if err := r.initialize(ctx); err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

func (r *rpc) close() {
	r.stop()
	native.Close(r.cmd, r.stdin, r.stdout)
}

func (r *rpc) scan(ctx context.Context) {
	defer close(r.frames)
	scanner := bufio.NewScanner(r.stdout)
	scanner.Buffer(nil, maxLine)
	for scanner.Scan() {
		if !utf8.Valid(scanner.Bytes()) {
			return
		}
		select {
		case r.frames <- bytes.Clone(scanner.Bytes()):
		case <-ctx.Done():
			return
		}
	}
}

func (r *rpc) initialize(ctx context.Context) error {
	info := &clientInfo{Name: clientName, Version: clientVersion}
	hello, err := r.call(ctx, initialize, parameters{ClientInfo: info})
	if err != nil {
		return err
	}
	r.version = protocolVersion(hello.UserAgent)
	if r.version == "" {
		return native.ErrUnsupported
	}
	if err := r.request(ctx, rpcInput{Method: initialized}); err != nil {
		return err
	}
	cfg, err := r.call(ctx, configRead, parameters{})
	if err != nil && !errors.Is(err, native.ErrUnsupported) {
		return err
	}
	if cfg.Config == nil {
		return nil
	}
	// 未覆盖 model_provider 时，Codex 使用内置 openai。启动或恢复后再次核对实际提供方。
	r.provider = cmp.Or(cfg.Config.Provider, defaultProvider)
	return nil
}

func (r *rpc) request(ctx context.Context, input rpcInput) error {
	raw, err := sonic.Marshal(input)
	if err != nil {
		return native.ErrNative
	}
	return r.write(ctx, raw)
}

// 管道写入可能在子进程停止读取后阻塞。到期终止自有进程组，释放所有读端。
func (r *rpc) write(ctx context.Context, raw []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	writer, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	stop := context.AfterFunc(writer, r.stop)
	defer stop()
	_, err := r.stdin.Write(append(raw, '\n'))
	if writer.Err() != nil {
		return writer.Err()
	}
	if err != nil {
		return native.ErrNative
	}
	return nil
}

func (r *rpc) next(ctx context.Context) (frame, error) {
	var f frame
	select {
	case <-ctx.Done():
		return f, ctx.Err()
	case raw, ok := <-r.frames:
		if !ok || sonic.Unmarshal(raw, &f) != nil {
			return f, cmp.Or(ctx.Err(), native.ErrNative)
		}
	}
	if f.Method != "" && len(f.ID) > 0 {
		return f, r.decline(ctx, f)
	}
	return f, nil
}

// 每个进程串行调用。只在 turn/start 的应答到达前暂存本轮可能用到的通知。
func (r *rpc) call(ctx context.Context, method string, p parameters) (rpcResult, error) {
	var zero rpcResult
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	r.seq++
	if err := r.request(ctx, rpcInput{ID: r.seq, Method: method, Params: p}); err != nil {
		return zero, err
	}
	size := 0
	for {
		f, err := r.next(ctx)
		if err != nil {
			return zero, err
		}
		if method == turnStart && isTurnEvent(f.Method) {
			size += len(f.Params) + len(f.Method)
			if size > maxEarlyBytes {
				return zero, native.ErrOutputLimit
			}
			r.early = append(r.early, f)
		}
		if string(f.ID) != strconv.Itoa(r.seq) {
			continue
		}
		if f.Error != nil && f.Error.Code == invalidRequest && strings.HasPrefix(f.Error.Message, invalidIDPrefix) {
			return zero, native.ErrTargetChanged
		}
		if f.Error != nil && (f.Error.Code == requestUnsupported || f.Error.Code == invalidRequest) {
			return zero, native.ErrUnsupported
		}
		if f.Error != nil || f.Result == nil {
			return zero, native.ErrNative
		}
		return *f.Result, nil
	}
}

func isTurnEvent(method string) bool {
	switch method {
	case itemStarted, itemCompleted, agentDelta, turnCompleted:
		return true
	}
	return false
}

// 任何服务端交互请求都终止本次操作。保留原始请求 ID，绝不回显请求中的指令或路径。
func (r *rpc) decline(ctx context.Context, f frame) error {
	type rejection struct {
		Decision    string    `json:"decision,omitempty"`
		Permissions *struct{} `json:"permissions,omitempty"`
	}
	type failure struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	type replyBody struct {
		ID     sonic.NoCopyRawMessage `json:"id"`
		Result *rejection             `json:"result,omitempty"`
		Error  *failure               `json:"error,omitempty"`
	}
	reply := replyBody{ID: f.ID}
	switch f.Method {
	case commandApproval, fileApproval:
		reply.Result = &rejection{Decision: declineCancel}
	case permissionApproval:
		reply.Result = &rejection{Permissions: &struct{}{}}
	case legacyExecApproval, legacyPatchApproval:
		reply.Result = &rejection{Decision: declineAbort}
	default:
		reply.Error = &failure{Code: requestUnsupported, Message: unsupported}
	}
	data, err := sonic.Marshal(reply)
	if err != nil {
		return native.ErrNative
	}
	if err := r.write(ctx, data); err != nil {
		return err
	}
	return native.ErrApprovalRequired
}
