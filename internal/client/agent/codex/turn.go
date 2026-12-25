package codex

import (
	"context"
	"strconv"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

type progress struct {
	ThreadID   string      `json:"threadId"`
	TurnID     string      `json:"turnId"`
	ItemID     string      `json:"itemId"`
	Delta      string      `json:"delta"`
	Moderation *moderation `json:"moderation"`
	Turn       turn        `json:"turn"`
	Item       item        `json:"item"`
}

type output struct {
	id     string
	text   strings.Builder
	closed bool
	hidden bool
}

type stream struct {
	threadID string
	turnID   string
	messages map[string]*output
	bytes    int
	emit     func(wire.Event) error
}

func (r *rpc) startTurn(ctx context.Context, id, text string, emit func(wire.Event) error) error {
	result, err := r.call(ctx, turnStart, parameters{
		ThreadID: id,
		Input:    []textInput{{Type: textType, Text: text, TextElements: []string{}}},
	})
	if err != nil {
		return err
	}
	if result.Turn.ID == emptyField || result.Turn.Status != inProgress {
		return native.ErrNative
	}
	s := stream{threadID: id, turnID: result.Turn.ID, messages: map[string]*output{}, emit: emit}
	if err := s.checkDisplay(result.Turn); err != nil {
		return err
	}
	if err := s.follow(ctx, r); err != nil {
		return err
	}
	// 完成通知可能只有摘要，必须再从原生持久历史读到同一轮。
	turns, _, err := r.turns(ctx, parameters{ThreadID: id, Limit: latestTurnLimit})
	if err != nil {
		return err
	}
	if len(turns) == emptyList || turns[firstTurn].ID != s.turnID || turns[firstTurn].Status != completed {
		return native.ErrNative
	}
	for _, saved := range turns[firstTurn].Items {
		if role, body := saved.visible(); role == roleUser && body == text {
			return s.finish(turns[firstTurn])
		}
	}
	return native.ErrNative
}

func (s *stream) follow(ctx context.Context, r *rpc) error {
	for {
		var f frame
		var err error
		if len(r.early) > emptyList {
			f, r.early = r.early[firstFrame], r.early[consumedFrame:]
		} else {
			f, err = r.next(ctx)
		}
		if err == nil {
			var finished bool
			finished, err = s.receive(f)
			if finished {
				return err
			}
		}
		if err != nil || ctx.Err() != nil {
			stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptTimeout)
			_, _ = r.call(stop, turnInterrupt, parameters{ThreadID: s.threadID, TurnID: s.turnID}) //nolint:errcheck // 保留原始失败原因，中断超时由自有进程回收兜底。
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}
}

func (s *stream) receive(f frame) (bool, error) {
	if !isTurnEvent(f.Method) {
		return false, nil
	}
	var p progress
	if sonic.Unmarshal(f.Params, &p) != nil {
		return false, native.ErrNative
	}
	if p.ThreadID != s.threadID {
		return false, nil
	}
	if f.Method == turnCompleted {
		if p.Turn.ID != s.turnID {
			return false, nil
		}
		switch p.Turn.Status {
		case completed:
			return true, s.checkDisplay(p.Turn)
		case interrupted:
			return true, context.Canceled
		default:
			return true, native.ErrNative
		}
	}
	if p.TurnID != s.turnID {
		return false, nil
	}
	// 当前协议的增量通常不携带显示规则，若工具显式返回则同样按该条目屏蔽。
	if f.Method == agentDelta {
		p.Item = item{Type: agentMessage, ID: p.ItemID, Moderation: p.Moderation}
	}
	if p.Item.hidden() {
		return false, s.hide(p.Item)
	}
	switch f.Method {
	case itemStarted:
		if p.Item.Type == agentMessage && p.Item.ID != emptyField {
			s.track(p.Item.ID)
		}
	case agentDelta:
		if out := s.messages[p.ItemID]; out != nil && !out.closed && !out.hidden {
			return false, s.append(out, p.Delta)
		}
	case itemCompleted:
		// 只接收本轮已声明的助手条目。缺少 started 的旧记录由完整持久历史补齐。
		if s.messages[p.Item.ID] != nil {
			return false, s.complete(p.Item)
		}
	}
	return false, nil
}

func (s *stream) checkDisplay(t turn) error {
	for _, i := range t.Items {
		if err := s.hide(i); err != nil {
			return err
		}
	}
	return nil
}

// 隐藏决定不可逆，已发出的增量也不能撤回。迟到的隐藏标记必须终止本轮。
func (s *stream) hide(i item) error {
	if !i.hidden() || i.ID == emptyField {
		return nil
	}
	out := s.track(i.ID)
	out.hidden = true
	if out.text.Len() > noBytes {
		return native.ErrNative
	}
	return nil
}

func (s *stream) finish(t turn) error {
	if err := s.checkDisplay(t); err != nil {
		return err
	}
	// 先按原生 ID 复核所有已发前缀，避免错误的回读消息被当作新回复追加。
	saved := map[string]string{}
	for _, i := range t.Items {
		if i.Type != agentMessage || strings.TrimSpace(i.ID) == emptyField || strings.TrimSpace(i.Text) == emptyField {
			continue
		}
		if out := s.messages[i.ID]; out != nil && out.hidden {
			continue
		}
		saved[i.ID] = i.Text
	}
	// 工具执行、空文字或只有提问都不足以确认本轮已回复。
	if len(saved) == emptyList {
		return native.ErrNative
	}
	for id, out := range s.messages {
		if !strings.HasPrefix(saved[id], out.text.String()) {
			return native.ErrNative
		}
	}
	for _, i := range t.Items {
		if err := s.complete(i); err != nil {
			return err
		}
	}
	return nil
}

func (s *stream) track(id string) *output {
	out := s.messages[id]
	if out == nil {
		out = &output{id: messagePrefix + strconv.Itoa(len(s.messages)+firstMessageNumber)}
		s.messages[id] = out
	}
	return out
}

func (s *stream) complete(i item) error {
	if i.Type != agentMessage || i.ID == emptyField || i.hidden() {
		return nil
	}
	out := s.track(i.ID)
	if out.hidden {
		return nil
	}
	extra, ok := strings.CutPrefix(i.Text, out.text.String())
	if !ok {
		return native.ErrNative
	}
	out.closed = true
	return s.append(out, extra)
}

func (s *stream) append(out *output, text string) error {
	s.bytes += len(text)
	if s.bytes > maxOutputBytes {
		return native.ErrOutputLimit
	}
	out.text.WriteString(text)
	return native.EmitDelta(out.id, text, s.emit)
}
