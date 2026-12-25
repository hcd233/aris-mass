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
		anchor := slices.IndexFunc(messages, func(m wire.Message) bool { return tupleID(scope, m.MessageID) == in.Before })
		if branch == emptyField || anchor < firstMessage {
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
		if m.MessageID == emptyField || seen[m.MessageID] || m.CreatedAt.IsZero() || !projectMessage(&m) {
			return wire.Event{}, ErrNative
		}
		seen[m.MessageID] = true
		m.MessageID = tupleID(in.SessionID, m.MessageID)
		data, err := sonic.Marshal(m)
		if err != nil {
			return wire.Event{}, ErrNative
		}
		if len(data) > space && len(page.Messages) > emptyPage {
			break
		}
		if len(data) > space && !shorten(&m, space) {
			return wire.Event{}, ErrOutputLimit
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

func projectMessage(m *wire.Message) bool {
	if m.Role != roleUser && m.Role != roleAssistant {
		return false
	}
	if m.Parts == nil {
		return m.Text != emptyField && utf8.ValidString(m.Text)
	}
	if m.Text != emptyField || len(m.Parts) == emptyList {
		return false
	}
	seen := make(map[string]bool, len(m.Parts))
	m.Parts = slices.Clone(m.Parts)
	for i, p := range m.Parts {
		if seen[p.ID] || m.Role == roleUser && p.Type != enum.AgentPartText {
			return false
		}
		seen[p.ID] = true
		part, err := SafePart(p)
		if err != nil {
			return false
		}
		m.Parts[i] = part
	}
	return true
}

func fits(m wire.Message, space int) bool {
	data, err := sonic.Marshal(m)
	return err == nil && len(data) <= space
}

// 只有首条消息就超过整页时才截断。优先保留正文和工具身份，按实际转义后的大小确定正文上限。
func shorten(m *wire.Message, space int) bool {
	for i, p := range m.Parts {
		m.Parts[i] = OmitDetail(p)
	}
	if fits(*m, space) {
		return true
	}
	text, parts := m.Text, slices.Clone(m.Parts)
	limitText := func(limit int) {
		if text != emptyField {
			m.Text = prefix(text, limit) + truncated
		}
		for i, p := range parts {
			if p.Type == enum.AgentPartText && len(p.Text) > limit+len(truncated) {
				p.Text = prefix(p.Text, limit) + truncated
			}
			m.Parts[i] = p
		}
	}
	limitText(noBytes)
	if fits(*m, space) {
		n := sort.Search(space+prefixSearchStep, func(limit int) bool {
			limitText(limit)
			return !fits(*m, space)
		})
		limitText(n - prefixSearchStep)
		return fits(*m, space)
	}
	// 即使没有详情，数千个工具的元数据也可能超过整页。保留有序前缀，显式说明省略。
	marker := wire.Part{ID: tupleID(m.MessageID, truncated), Type: enum.AgentPartText, Text: truncated}
	raw, err := sonic.Marshal(marker)
	if err != nil {
		return false
	}
	minimal := m.Parts
	n := sort.Search(len(minimal), func(i int) bool {
		m.Parts = minimal[:i+nextIndex]
		return !fits(*m, space-len(raw)-messageSeparatorBytes)
	})
	m.Parts = minimal[:n]
	m.Parts = append(m.Parts, marker)
	return fits(*m, space)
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
