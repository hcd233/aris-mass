package usecase

import (
	"bytes"
	"context"
	"errors"
	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/llmproxy/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/util"
	"io"
	"net/http"
	"strings"
	"sync"
)

const (
	googleDone              = "completed"
	googleNeedsAction       = "requires_action"
	googleNeedsContinuation = "requires_continuation"
	googleFailed            = "failed"
	googleCanceled          = "cancelled" //nolint:misspell // Google wire spelling.
	googleIncomplete        = "incomplete"
	googleErrorEvent        = "error"
	googleCompletedEvent    = "interaction.completed"
	googleDataPrefix        = "data:"
)

const googleIncompleteMessage = "Google interaction did not complete"

const googleAuditBufferLimit = 16 << 20

type googleUsage struct {
	Input   int `json:"total_input_tokens"`
	Cached  int `json:"total_cached_tokens"`
	Output  int `json:"total_output_tokens"`
	Thought int `json:"total_thought_tokens"`
	Total   int `json:"total_tokens"`
	Tool    int `json:"total_tool_use_tokens"`
}

func (g googleUsage) apply(t *dto.ModelCallAuditTask) {
	t.CacheReadInputTokens = min(g.Input, g.Cached)
	t.InputTokens = max(0, g.Input-t.CacheReadInputTokens)
	t.OutputTokens = g.Output + g.Thought
	if g.Total > 0 {
		t.InputTokens += min(g.Tool, max(0, g.Total-g.Input-t.OutputTokens))
	}
}
func (g googleUsage) reportable() int64 {
	if g.Total > 0 {
		return int64(g.Total)
	}
	return int64(g.Input + g.Output + g.Thought)
}

type googleResult struct {
	Status string       `json:"status"`
	Usage  *googleUsage `json:"usage"`
}
type googleFrame struct {
	Event       string       `json:"event_type"`
	Interaction googleResult `json:"interaction"`
}

// googleAuditBody observes bytes without changing the downstream stream. Bounded scratch
// space: a large content frame may be skipped, but cannot consume the next usage frame.
type googleAuditBody struct {
	io.ReadCloser
	buf, data                                  []byte
	skipLine, skipEvent, complete, failed, eof bool
	usage                                      googleUsage
	once                                       sync.Once
	finish                                     func(googleUsage, bool)
}

func (b *googleAuditBody) result(r googleResult) {
	if r.Usage != nil {
		b.usage = *r.Usage
	}
	switch r.Status {
	case googleDone, googleNeedsAction, googleNeedsContinuation:
		b.complete = true
	case googleFailed, googleCanceled, googleIncomplete:
		b.failed = true
		b.complete = true
	}
}
func (b *googleAuditBody) event() {
	if !b.skipEvent && len(b.data) > 0 {
		var e googleFrame
		if sonic.Unmarshal(b.data, &e) == nil {
			if e.Interaction.Usage != nil {
				b.usage = *e.Interaction.Usage
			}
			switch e.Event {
			case googleErrorEvent:
				b.failed = true
			case googleCompletedEvent:
				b.result(e.Interaction)
				b.complete = true
			}
		}
	}
	b.data = b.data[:0]
	b.skipEvent = false
}
func (b *googleAuditBody) line() {
	if b.skipLine {
		b.skipEvent = true
		return
	}
	line := bytes.TrimSuffix(b.buf, []byte("\r"))
	if len(line) == 0 {
		b.event()
		return
	}
	if v, ok := bytes.CutPrefix(line, []byte(googleDataPrefix)); ok && !b.skipEvent {
		if len(b.data)+len(v)+1 > googleAuditBufferLimit {
			b.skipEvent = true
			return
		}
		if len(b.data) > 0 {
			b.data = append(b.data, '\n')
		}
		b.data = append(b.data, bytes.TrimPrefix(v, []byte(" "))...)
	}
}
func (b *googleAuditBody) observe(p []byte) {
	for len(p) > 0 {
		part := p
		idx := bytes.IndexByte(p, '\n')
		if idx >= 0 {
			part = p[:idx]
		}
		if !b.skipLine && len(b.buf)+len(part) <= googleAuditBufferLimit {
			b.buf = append(b.buf, part...)
		} else {
			b.skipLine = true
		}
		if idx < 0 {
			return
		}
		b.line()
		b.buf = b.buf[:0]
		b.skipLine = false
		p = p[idx+1:]
	}
}
func (b *googleAuditBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.observe(p[:n])
	if errors.Is(err, io.EOF) {
		b.eof = true
	}
	return n, err
}
func (b *googleAuditBody) Close() error {
	var err error
	b.once.Do(func() { err = b.ReadCloser.Close(); b.finish(b.usage, b.eof && b.complete && !b.failed) })
	return err
}
func (u *googleNative) interaction(ctx context.Context, c service.Candidate, ep vo.UpstreamEndpoint, body []byte) (*port.GoogleRelay, error) {
	auditCtx := util.CopyContextValues(ctx)
	auditCtx = context.WithValue(auditCtx, constant.CtxKeyTokenUsageReporter, ctx.Value(constant.CtxKeyTokenUsageReporter))
	out := callOutcome{model: c.Model, endpoint: c.Endpoint.Name(), apiProtocol: enum.ProtocolGoogleInteraction, upstreamProtocol: enum.ProtocolGoogleInteraction}
	relay, err := u.proxy.ForwardInteraction(ctx, ep, body)
	if err != nil {
		out.err = err
		recordModelCall(auditCtx, u.submit, nil, out)
		return nil, err
	}
	status := relay.Status
	finish := func(g googleUsage, success bool) {
		out.usage = g
		switch {
		case status < http.StatusOK || status >= http.StatusMultipleChoices:
			out.err = &model.UpstreamError{StatusCode: status}
		case !success:
			out.err = &model.UpstreamError{StatusCode: http.StatusBadGateway, Body: googleIncompleteMessage}
		default:
			out.successStatus = true
		}
		recordModelCall(auditCtx, u.submit, nil, out)
	}
	if !strings.HasPrefix(relay.ContentType, constant.HTTPContentTypeEventStream) {
		// 一次读取：校验完整响应后衔接 HTTP 输出；直接从原始字节提取计量，不再保留第二份审计缓冲。
		raw, readErr := io.ReadAll(relay.Body)
		closeErr := relay.Body.Close()
		if readErr != nil || closeErr != nil {
			finish(googleUsage{}, false)
			return nil, ierr.New(ierr.ErrProxyRequest, "incomplete Google response")
		}
		var result googleResult
		if status >= http.StatusOK && status < http.StatusMultipleChoices && sonic.Unmarshal(raw, &result) != nil {
			finish(googleUsage{}, false)
			return nil, ierr.New(ierr.ErrProxyRequest, "invalid Google response")
		}
		observed := googleAuditBody{}
		observed.result(result)
		finish(observed.usage, observed.complete && !observed.failed)
		relay.Body = io.NopCloser(bytes.NewReader(raw))
		return relay, nil
	}
	relay.Body = &googleAuditBody{ReadCloser: relay.Body, finish: finish}
	return relay, nil
}
