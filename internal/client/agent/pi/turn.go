package pi

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

type reply struct {
	id     string
	at     int64
	block  int
	body   strings.Builder
	text   string
	reason string
}

type turn struct {
	id       string
	text     string
	userTime int64
	emit     func(wire.Event) error
	current  *reply
	nextID   int
	replies  []*reply
	bytes    int
	settled  bool
	failed   bool
	ended    bool
}

func (t *turn) receive(f frame) error {
	if t.settled {
		return native.ErrNative
	}
	switch f.Type {
	case messageStart:
		if f.Message.Role == roleAssistant {
			if t.current != nil || t.userTime == unsetTimestamp {
				return native.ErrNative
			}
			// 已发出的增量不能撤回。失败的消息也要占用独立标识。
			t.current = &reply{id: t.id + replySeparator + strconv.Itoa(t.nextID), at: f.Message.Timestamp}
			t.nextID++
		}
	case messageUpdate:
		if f.Update.Type == textDelta {
			return t.delta(f.Update)
		}
	case messageEnd:
		return t.finish(f.Message)
	case agentEnd:
		t.ended = !f.Retry
		// 一次低层请求失败后 Pi 仍可能自动重试。
		hasError := slices.ContainsFunc(f.Messages, func(m message) bool {
			return m.Role == roleAssistant && !successful(m.Stop)
		})
		t.failed = t.ended && (t.failed || hasError)
	case retryEnd:
		if !f.Success {
			t.failed = true
		}
	case agentSettled:
		t.settled = true
		if f.Aborted != nil && *f.Aborted {
			return context.Canceled
		}
		if f.Aborted == nil || !t.ended || t.current != nil || t.failed || len(t.replies) == emptyList {
			return native.ErrNative
		}
		// 总字节预算含失败尝试，只有成功消息的文本能作为完成依据。
		hasText := slices.ContainsFunc(t.replies, func(out *reply) bool { return out.text != emptyField })
		if !hasText || t.replies[len(t.replies)-lastReplyOffset].reason == toolUse {
			return native.ErrNative
		}
	}
	return nil
}

func successful(reason string) bool {
	return reason == stop || reason == length || reason == toolUse
}

func (t *turn) delta(u update) error {
	out := t.current
	if out == nil || u.Index < out.block {
		return native.ErrNative
	}
	t.bytes += len(u.Delta)
	if t.bytes > maxOutput {
		return native.ErrOutputLimit
	}
	out.block = u.Index
	out.body.WriteString(u.Delta)
	return native.EmitDelta(out.id, u.Delta, t.emit)
}

func (t *turn) finish(m message) error {
	switch m.Role {
	case roleUser:
		text, err := m.text()
		if err != nil || text != t.text || t.userTime != unsetTimestamp || m.Timestamp <= unsetTimestamp {
			return native.ErrNative
		}
		t.userTime = m.Timestamp
	case roleAssistant:
		out := t.current
		t.current = nil
		if out == nil || out.at <= unsetTimestamp || out.at != m.Timestamp {
			return native.ErrNative
		}
		if !successful(m.Stop) {
			t.failed = true
			return nil
		}
		text, err := m.text()
		if err != nil || !strings.HasPrefix(text, out.body.String()) {
			return native.ErrNative
		}
		t.bytes += len(text) - out.body.Len()
		if t.bytes > maxOutput {
			return native.ErrOutputLimit
		}
		out.text, out.reason = text, m.Stop
		t.replies = append(t.replies, out)
	}
	return nil
}

// 只匹配原叶之后追加的这一轮，防止相同问题、旧回复或旁支冒充已保存的输出。
func (t *turn) verify(before, after *session) error {
	added := []node{}
	for id := after.leaf; id != before.leaf; {
		if _, old := before.nodes[id]; old || id == emptyField {
			return native.ErrNative
		}
		n := after.nodes[id]
		id = n.parent
		if n.visible.Role == roleAssistant && !successful(n.stop) && len(added) == emptyList {
			return native.ErrNative
		}
		if n.visible.Role == roleUser || n.visible.Role == roleAssistant && successful(n.stop) {
			added = append(added, n)
		}
	}
	slices.Reverse(added)
	if len(added) != len(t.replies)+userMessageCount {
		return native.ErrNative
	}
	first := added[userMessageIndex]
	if first.visible.Role != roleUser || first.visible.Text != t.text || first.at != t.userTime {
		return native.ErrNative
	}
	for i, out := range t.replies {
		n := added[i+userMessageCount]
		if n.visible.Role != roleAssistant || n.visible.Text != out.text || n.at != out.at || n.stop != out.reason {
			return native.ErrNative
		}
	}
	for _, out := range t.replies {
		if err := native.EmitDelta(out.id, out.text[out.body.Len():], t.emit); err != nil {
			return err
		}
	}
	return nil
}
