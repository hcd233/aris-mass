package pi

import (
	"cmp"
	"context"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
)

type rpc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	frames chan []byte
	stop   func()
	seq    int
}

type command struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Message  string `json:"message,omitempty"`
	Name     string `json:"name,omitempty"`
	Provider string `json:"provider,omitempty"`
	ModelID  string `json:"modelId,omitempty"`
	Level    string `json:"level,omitempty"`
	Canceled bool   `json:"cancelled,omitzero"` //nolint:misspell // Pi RPC 的取消字段沿用协议拼写。
}

type registered struct {
	Name string `json:"name"`
}

type result struct {
	File        string       `json:"sessionFile"`
	ID          string       `json:"sessionId"`
	Name        string       `json:"sessionName"`
	Streaming   *bool        `json:"isStreaming"`
	Compacting  *bool        `json:"isCompacting"`
	Pending     *int         `json:"pendingMessageCount"`
	Count       *int         `json:"messageCount"`
	Model       *model       `json:"model"`
	Models      []model      `json:"models"`
	Levels      []string     `json:"levels"`
	Level       string       `json:"thinkingLevel"`
	Commands    []registered `json:"commands"`
	Disposition string       `json:"disposition"`
}

type update struct {
	Type  string `json:"type"`
	Index int    `json:"contentIndex"`
	Delta string `json:"delta"`
}

type frame struct {
	ID         string                 `json:"id"`
	Type       string                 `json:"type"`
	Command    string                 `json:"command"`
	Success    *bool                  `json:"success"`
	Error      string                 `json:"error"`
	Data       *result                `json:"data"`
	Message    message                `json:"-"`
	RawMessage sonic.NoCopyRawMessage `json:"message"`
	Method     string                 `json:"method"`
	Update     update                 `json:"assistantMessageEvent"`
	Messages   []message              `json:"messages"`
	CallID     string                 `json:"toolCallId"`
	ToolName   string                 `json:"toolName"`
	Args       sonic.NoCopyRawMessage `json:"args"`
	Result     struct {
		Terminate bool `json:"terminate"`
	} `json:"result"`
	IsError *bool `json:"isError"`
	Retry   bool  `json:"willRetry"`
	Aborted *bool `json:"aborted"`
}

func connect(ctx context.Context, binary, cwd, path string) (*rpc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args := []string{modeArg, rpcMode}
	if path != emptyField {
		args = append(args, sessionArg, path)
	}
	child, kill := context.WithCancel(context.WithoutCancel(ctx))
	detach := context.AfterFunc(ctx, func() { time.AfterFunc(killTimeout, kill) })
	cmd, stdin, stdout, err := native.Start(child, binary, cwd, args)
	if err != nil {
		detach()
		kill()
		return nil, err
	}
	r := &rpc{cmd: cmd, stdin: stdin, stdout: stdout, frames: make(chan []byte), stop: func() { detach(); kill() }}
	go native.ReadLines(child, stdout, r.frames)
	return r, nil
}

func (r *rpc) close() {
	r.stop()
	native.Close(r.cmd, r.stdin, r.stdout)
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
	switch f.Type {
	case interaction:
		return frame{}, r.dismiss(ctx, f)
	case messageStart, messageEnd:
		if sonic.Unmarshal(f.RawMessage, &f.Message) != nil {
			return frame{}, native.ErrNative
		}
	}
	return f, nil
}

// 非阻塞 UI 通知不含对话输出。对话框只回传原始请求标识和取消标志。
func (r *rpc) dismiss(ctx context.Context, f frame) error {
	switch f.Method {
	case notify, setStatus, setWidget, setTitle, setEditor:
		return nil
	}
	if f.ID != emptyField {
		raw, err := sonic.Marshal(command{ID: f.ID, Type: dismissUI, Canceled: true})
		if err == nil {
			_ = native.WriteLine(ctx, r.stdin, raw, r.stop) //nolint:errcheck // 原生写入失败时立即收回自有进程，仍报告未授权。
		}
	}
	return native.ErrApprovalRequired
}

func (f frame) reply(command string) (result, error) {
	if f.Command != command || f.Success == nil {
		return result{}, native.ErrNative
	}
	if !*f.Success && command == getModels && f.Error == unknownModels && f.Data == nil {
		return result{}, native.ErrUnsupported
	}
	if !*f.Success || f.Error != emptyField {
		return result{}, native.ErrNative
	}
	if f.Data == nil {
		return result{}, nil
	}
	// 部分解码路径会将数组中的 null 解为字符串零值，不能把坏表当成可用档位。
	if command == getLevels {
		for _, level := range f.Data.Levels {
			if strings.TrimSpace(level) == emptyField {
				return result{}, native.ErrNative
			}
		}
	}
	return *f.Data, nil
}

// 命令串行发出，命令响应前也可能已有本轮事件。
func (r *rpc) call(ctx context.Context, cmd command, t *turn) (result, error) {
	ctx, cancel := context.WithTimeout(ctx, responseTimeout)
	defer cancel()
	r.seq++
	cmd.ID = strconv.Itoa(r.seq)
	raw, err := sonic.Marshal(cmd)
	if err != nil {
		return result{}, native.ErrNative
	}
	if err := native.WriteLine(ctx, r.stdin, raw, r.stop); err != nil {
		return result{}, err
	}
	for {
		f, err := r.next(ctx)
		if err != nil {
			return result{}, err
		}
		if f.Type == response && f.ID == cmd.ID {
			return f.reply(cmd.Type)
		}
		if t != nil {
			if err := t.receive(f); err != nil {
				return result{}, err
			}
		}
	}
}

func (r *rpc) state(ctx context.Context) (result, error) {
	s, err := r.call(ctx, command{Type: getState}, nil)
	if err != nil {
		return result{}, err
	}
	if s.ID == emptyField || s.File == emptyField || s.Streaming == nil ||
		s.Compacting == nil || s.Pending == nil || s.Count == nil {
		return result{}, native.ErrUnsupported
	}
	if *s.Streaming || *s.Compacting || *s.Pending != noPending {
		return result{}, native.ErrBusy
	}
	return s, nil
}

// Pi 会把斜杠后的名称当成扩展命令、模板或技能。保留普通绝对路径输入。
func (r *rpc) checkPrompt(ctx context.Context, text string) error {
	name, ok := strings.CutPrefix(strings.Fields(text)[commandIndex], commandPrefix)
	if !ok {
		return nil
	}
	data, err := r.call(ctx, command{Type: getCommands}, nil)
	if err != nil {
		return err
	}
	if data.Commands == nil {
		return native.ErrUnsupported
	}
	for _, c := range data.Commands {
		if c.Name == emptyField || c.Name == name {
			return native.ErrUnsupported
		}
	}
	return nil
}

func (r *rpc) generate(ctx context.Context, t *turn) error {
	data, err := r.call(ctx, command{Type: prompt, Message: t.text}, t)
	if err == nil && data.Disposition != started {
		err = native.ErrUnsupported
	}
	for err == nil && !t.settled {
		var f frame
		f, err = r.next(ctx)
		if err == nil {
			err = t.receive(f)
		}
	}
	if err != nil && !t.settled {
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), abortTimeout)
		_, _ = r.call(shutdown, command{Type: abort}, nil) //nolint:errcheck // 保留原始错误，超时后由进程组回收兜底。
		cancel()
	}
	return cmp.Or(ctx.Err(), err)
}
