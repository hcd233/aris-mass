package native

import (
	"math"
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

var (
	ErrHistoryChanged = ierr.New(ierr.ErrValidation, enum.AgentReasonHistoryChanged)
	ErrOutputLimit    = ierr.New(ierr.ErrQuotaExceeded, enum.AgentReasonOutputLimit)
)

// History 从正序的原生可见消息取一页。branch 取稳定分支根，无法稳定标识时传空禁用翻页。
func History(in wire.TaskInput, branch string, messages []wire.Message) (wire.Event, error) {
	scope := tupleID(in.MachineID, in.Harness, in.WorkspaceID, in.SessionID, branch)
	if in.Before != emptyField {
		if branch == emptyField {
			return wire.Event{}, ErrHistoryChanged
		}
		anchor := slices.IndexFunc(messages, func(m wire.Message) bool { return tupleID(scope, m.MessageID) == in.Before })
		if anchor < firstMessage {
			return wire.Event{}, ErrHistoryChanged
		}
		messages = messages[:anchor]
	}
	page := wire.Event{Type: enum.AgentEventHistory, Messages: []wire.Message{}}
	// 在实发前 seq 未确定，按最大整数和非空游标预留页头。
	header, err := sonic.Marshal(wire.Event{Seq: math.MaxInt64, Type: page.Type, Before: &scope, Messages: page.Messages})
	if err != nil {
		return wire.Event{}, ErrNative
	}
	space := maxHistoryBytes - len(header)
	seen := map[string]bool{}
	for idx, m := range slices.Backward(messages) {
		if len(page.Messages) == maxHistoryMessages || space <= noBytes {
			break
		}
		if m.MessageID == emptyField || seen[m.MessageID] || m.CreatedAt.IsZero() ||
			m.Text == emptyField || !utf8.ValidString(m.Text) {
			return wire.Event{}, ErrNative
		}
		seen[m.MessageID] = true
		m.MessageID = tupleID(in.SessionID, m.MessageID)
		data, err := sonic.Marshal(m)
		if err != nil {
			return wire.Event{}, ErrNative
		}
		if len(data) > space {
			if len(page.Messages) > emptyPage {
				break
			}
			m.Text = shorten(m, space)
		}
		page.Messages = append(page.Messages, m)
		space -= len(data) + messageSeparatorBytes
		if branch != emptyField && idx > firstMessage {
			cursor := tupleID(scope, messages[idx].MessageID)
			page.Before = &cursor
		} else {
			page.Before = nil
		}
	}
	slices.Reverse(page.Messages)
	// 上报异步进行，不能等服务端拒收历史后才阻止本机发送 prompt。
	if !slices.IsSortedFunc(page.Messages, func(a, b wire.Message) int { return a.CreatedAt.Compare(b.CreatedAt) }) {
		return wire.Event{}, ErrNative
	}
	return page, nil
}

// 只有一条消息就超过整页时才截断。转义长度由实际 JSON 编码决定。
func shorten(m wire.Message, space int) string {
	text := m.Text
	n := sort.Search(min(len(text), space)+prefixSearchStep, func(i int) bool {
		m.Text = prefix(text, i) + truncated
		data, err := sonic.Marshal(m)
		return err != nil || len(data) > space
	})
	return prefix(text, n-prefixSearchStep) + truncated
}

func prefix(text string, n int) string {
	if n <= noBytes {
		return emptyField
	}
	if len(text) <= n {
		return text
	}
	for n > noBytes && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// EmitDelta 按 UTF-8 边界拆分，并为控制字符在批次内的 JSON 转义预留空间。
func EmitDelta(id, text string, emit func(wire.Event) error) error {
	if !utf8.ValidString(text) {
		return ErrNative
	}
	for text != emptyField {
		part := prefix(text, maxDeltaBytes)
		if err := emit(wire.Event{Type: enum.AgentEventDelta, MessageID: id, Text: part}); err != nil {
			return err
		}
		text = text[len(part):]
	}
	return nil
}
