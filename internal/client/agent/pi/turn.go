package pi

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type reply struct {
	id         string
	at         int64
	stream     strings.Builder
	streamed   int
	body       *contents
	reason     string
	hidden     bool
	terminated map[string]bool
}

type turn struct {
	id         string
	text       string
	userTime   int64
	userParent string
	emit       func(wire.Event) error
	current    *reply
	nextID     int
	replies    []*reply
	bytes      int
	results    int
	legacy     bool
	settled    bool
	failed     bool
	ended      bool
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
			t.current = &reply{id: native.VisibleID(t.id, strconv.Itoa(t.nextID)), at: f.Message.Timestamp,
				hidden: f.Message.Hidden || f.Message.Redacted}
			t.ended = false
			t.nextID++
		}
	case messageUpdate:
		if f.Update.Type == textDelta {
			return t.delta(f.Update)
		}
	case messageEnd:
		return t.finish(f.Message)
	case toolStart:
		return t.startTool(f)
	case toolEnd:
		t.recordTermination(f)
	case agentEnd:
		t.ended = !f.Retry
		// 一次低层请求失败后 Pi 仍可能自动重试。
		hasError := slices.ContainsFunc(f.Messages, func(m message) bool {
			return m.Role == roleAssistant && !successful(m.Stop)
		})
		t.failed = t.ended && (t.failed || hasError)
	case retryEnd:
		if f.Success == nil || !*f.Success {
			t.failed = true
		}
	case agentSettled:
		return t.settle(f.Aborted)
	}
	return nil
}

func (t *turn) settle(aborted *bool) error {
	t.settled = true
	if aborted != nil && *aborted {
		return context.Canceled
	}
	if aborted == nil || !t.ended || t.current != nil || t.failed || len(t.replies) == emptyList {
		return native.ErrNative
	}
	visible := slices.ContainsFunc(t.replies, func(out *reply) bool { return len(out.body.parts) > emptyList })
	last := t.replies[len(t.replies)-lastReplyOffset]
	if !visible || last.reason == toolUse && !last.allTerminated() {
		return native.ErrNative
	}
	return nil
}

// 扩展可在 message_end 替换结果；提前的执行帧只提供终止证据，不发布内容。
func (t *turn) recordTermination(f frame) {
	out := t.active()
	if out == nil || out.reason != toolUse || f.IsError == nil || out.body.index(f.CallID, f.ToolName) < firstPart {
		return
	}
	if out.terminated == nil {
		out.terminated = map[string]bool{}
	}
	out.terminated[f.CallID] = f.Result.Terminate
}

func (out *reply) allTerminated() bool {
	if !out.body.completeTools() {
		return false
	}
	for call := range out.body.calls {
		if !out.terminated[call] {
			return false
		}
	}
	return true
}

func successful(reason string) bool {
	return reason == stop || reason == length || reason == toolUse
}

// Pi 的 thinking_delta/toolcall_delta 没有最终可见性。首段正文可实时发送，
// 其余块等 message_end 按内容索引一次定位，避免后面的正文抢在思考或工具之前。
func (t *turn) delta(u update) error {
	out := t.current
	if out == nil || u.Index < firstPart {
		return native.ErrNative
	}
	t.bytes += len(u.Delta)
	if t.bytes > maxOutput {
		return native.ErrOutputLimit
	}
	out.streamed += len(u.Delta)
	if out.hidden || u.Index != firstPart || u.Delta == emptyField {
		return nil
	}
	out.stream.WriteString(u.Delta)
	return t.appendText(out.id, u.Delta)
}

func (t *turn) appendText(id, text string) error {
	if t.legacy {
		return native.EmitDelta(id, text, t.emit)
	}
	p := wire.Part{ID: id, Type: enum.AgentPartText, Text: text}
	return native.EmitPart(id, enum.AgentOpAppend, p, t.emit)
}

func (t *turn) publish(out *reply) error {
	var size int
	for _, p := range out.body.parts {
		if p.Type == enum.AgentPartText {
			size += len(p.Text)
		}
	}
	t.bytes += max(noBytes, size-out.streamed)
	if t.bytes > maxOutput {
		return native.ErrOutputLimit
	}
	prefix := out.stream.String()
	if prefix != emptyField && (len(out.body.parts) == emptyList || out.body.parts[firstPart].Type != enum.AgentPartText) {
		return native.ErrNative
	}
	for i := range out.body.parts {
		part := out.body.visible(out.id, i)
		if i == firstPart && part.Type == enum.AgentPartText && strings.HasPrefix(part.Text, prefix) {
			if suffix := part.Text[len(prefix):]; suffix != emptyField {
				if err := t.appendText(out.id, suffix); err != nil {
					return err
				}
			}
			continue
		}
		if err := native.EmitPart(out.id, enum.AgentOpPut, part, t.emit); err != nil {
			return err
		}
	}
	out.stream.Reset()
	return nil
}

func (t *turn) active() *reply {
	if t.current != nil || len(t.replies) == emptyList || t.failed || t.ended {
		return nil
	}
	return t.replies[len(t.replies)-lastReplyOffset]
}

func (t *turn) startTool(f frame) error {
	out := t.active()
	if out == nil {
		return nil
	}
	i := out.body.index(f.CallID, f.ToolName)
	if i < firstPart || len(f.Args) == noBytes {
		return nil
	}
	p := out.body.parts[i]
	if p.Input != nil || p.Redacted || p.Phase != started {
		return nil
	}
	p.Input, p.Redacted = arguments(f.Args)
	safe, err := native.SafePart(p)
	if err != nil {
		return err
	}
	out.body.parts[i] = safe
	return native.EmitPart(out.id, enum.AgentOpPut, out.body.visible(out.id, i), t.emit)
}

func (t *turn) completeTool(m message) error {
	// partialResult 的累加语义由工具定义，不把它当成已确认的输出。
	out := t.active()
	if out == nil {
		return nil
	}
	i := out.body.apply(m.outcome())
	if i < firstPart {
		return nil
	}
	return native.EmitPart(out.id, enum.AgentOpPut, out.body.visible(out.id, i), t.emit)
}

func (t *turn) finish(m message) error {
	switch m.Role {
	case roleUser:
		text, err := m.text()
		if err != nil || text != t.text || t.userTime != unsetTimestamp || m.Timestamp <= unsetTimestamp {
			return native.ErrNative
		}
		t.userTime = m.Timestamp
	case roleToolResult:
		return t.completeTool(m)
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
		m.Hidden = m.Hidden || out.hidden
		body, err := m.project()
		if err != nil {
			return native.ErrNative
		}
		out.body, out.reason = body, m.Stop
		t.replies = append(t.replies, out)
		return t.publish(out)
	}
	return nil
}

// 只匹配原叶之后追加的这一轮，防止相同问题、旧回复或旁支冒充已保存的输出。
func (t *turn) verify(before, after *session) ([]node, error) {
	added := []node{}
	for id := after.leaf; id != before.leaf; {
		if _, old := before.nodes[id]; old || id == emptyField {
			return nil, native.ErrNative
		}
		n := after.nodes[id]
		id = n.parent
		if n.visible.Role == roleAssistant && !successful(n.stop) && len(added) == emptyList {
			return nil, native.ErrNative
		}
		if n.visible.Role == roleUser || n.visible.Role == roleAssistant && successful(n.stop) {
			added = append(added, n)
		}
	}
	slices.Reverse(added)
	if len(added) != len(t.replies)+userMessageCount {
		return nil, native.ErrNative
	}
	first := added[userMessageIndex]
	if first.visible.Role != roleUser || first.visible.Text != t.text || first.at != t.userTime {
		return nil, native.ErrNative
	}
	t.userParent = first.parent
	replies := added[userMessageCount:]
	// 先撤销所有能对齐的旧输出，不让前一处冲突阻止后续清除。
	var mismatch bool
	for i, out := range t.replies {
		n := replies[i]
		if n.visible.Role != roleAssistant || n.body == nil || n.at != out.at || n.stop != out.reason {
			mismatch = true
			continue
		}
		if err := t.clearOutputs(out, n.body); err != nil {
			return nil, err
		}
	}
	if mismatch {
		return nil, native.ErrNative
	}
	for i, out := range t.replies {
		if err := t.verifyParts(out, replies[i].body); err != nil {
			return nil, err
		}
	}
	return replies, nil
}

func samePartID(a, b wire.Part) bool {
	return a.ID == b.ID && a.Type == b.Type && a.Name == b.Name && a.CallID == b.CallID
}

func (t *turn) clearOutputs(out *reply, saved *contents) error {
	// 过滤隐藏块后切片下标可能不同，ID 仍是原生内容索引。
	hidden := map[string]int{}
	for i, p := range saved.parts {
		if saved.explicit[i] && p.Redacted && p.Output == nil {
			hidden[p.ID] = i
		}
	}
	for i, live := range out.body.parts {
		j, ok := hidden[live.ID]
		if !ok || live.Output == nil || !samePartID(live, saved.parts[j]) {
			continue
		}
		if err := t.putTool(out, i, saved.parts[j]); err != nil {
			return err
		}
	}
	return nil
}

func (t *turn) verifyParts(out *reply, saved *contents) error {
	if len(saved.parts) != len(out.body.parts) {
		return native.ErrNative
	}
	for i, p := range saved.parts {
		live := out.body.parts[i]
		if !samePartID(p, live) || p.Text != live.Text {
			return native.ErrNative
		}
		if p.Type != enum.AgentPartTool {
			continue
		}
		if p.Input != nil && !sameDetail(p.Input, live.Input) {
			return native.ErrNative
		}
		if p.Phase != live.Phase && (out.body.explicit[i] || live.Phase != started) {
			return native.ErrNative
		}
		if out.body.explicit[i] && !sameDetail(p.Output, live.Output) {
			return native.ErrNative
		}
		if p.Phase != started {
			t.results++
		}
	}
	return nil
}

// 整轮核对通过后才允许补齐缺省结果。
func (t *turn) fillTools(saved []node) error {
	for i, out := range t.replies {
		for j, p := range saved[i].body.parts {
			live := out.body.parts[j]
			if p.Type != enum.AgentPartTool || p.Phase == live.Phase && sameDetail(p.Output, live.Output) {
				continue
			}
			if err := t.putTool(out, j, p); err != nil {
				return err
			}
		}
	}
	return nil
}

func (t *turn) putTool(out *reply, i int, saved wire.Part) error {
	part := out.body.visible(out.id, i)
	part.Phase, part.Output = saved.Phase, saved.Output
	part.Redacted = part.Redacted || saved.Redacted
	part.Truncated = part.Truncated || saved.Truncated
	return native.EmitPart(out.id, enum.AgentOpPut, part, t.emit)
}
