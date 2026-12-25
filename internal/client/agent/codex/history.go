package codex

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type turn struct {
	ID        string `json:"id"`
	ItemsView string `json:"itemsView"`
	Status    string `json:"status"`
	StartedAt int64  `json:"startedAt"`
	Items     []item `json:"items"`
}

func (i item) visible() (role, text string) {
	if i.hidden() {
		return emptyField, emptyField
	}
	switch i.Type {
	case agentMessage:
		return roleAssistant, i.Text
	case userMessage:
		var parts []part
		if sonic.Unmarshal(i.Content, &parts) != nil {
			return emptyField, emptyField
		}
		var body strings.Builder
		for _, part := range parts {
			if part.Type == textType && !part.hidden() {
				body.WriteString(part.Text)
			}
		}
		return roleUser, body.String()
	}
	return emptyField, emptyField
}

func (r *rpc) baseline(ctx context.Context, target native.Target, in wire.TaskInput, emit func(wire.Event) error) error {
	method := threadRead
	p := parameters{ThreadID: target.NativeID}
	if in.Action == enum.AgentActionSend {
		method = threadResume
		p.ExcludeTurns = true
	}
	result, err := r.call(ctx, method, p)
	if err != nil {
		return err
	}
	if err := r.verify(result.Thread, target, in.Action); err != nil {
		return err
	}
	if method == threadResume && result.Provider != r.provider {
		if target.Model != nil {
			return native.ErrTargetChanged
		}
		return native.ErrUnsupported
	}
	page, err := r.history(ctx, in, target)
	if err != nil {
		return err
	}
	return emit(page)
}

func (r *rpc) turns(ctx context.Context, p parameters) (turns []turn, next string, err error) {
	p.ItemsView, p.SortDirection = full, descending
	result, err := r.call(ctx, turnsList, p)
	if err != nil {
		return nil, emptyField, err
	}
	if sonic.Unmarshal(result.Data, &turns) != nil || turns == nil {
		return nil, emptyField, native.ErrUnsupported
	}
	for _, t := range turns {
		if t.ItemsView != full {
			return nil, emptyField, native.ErrUnsupported
		}
	}
	return turns, result.Next, nil
}

// Codex 的轮次倒序，轮内条目正序。跳过锚点之后的整页，取够一页可见消息即停止。
func (r *rpc) history(ctx context.Context, in wire.TaskInput, target native.Target) (wire.Event, error) {
	id := target.NativeID
	p := parameters{ThreadID: id, Limit: turnPageSize}
	seen := map[string]bool{}
	branch := id
	newer := []wire.Message{}
	for range maxCursorPages {
		turns, next, err := r.turns(ctx, p)
		if err != nil {
			return wire.Event{}, err
		}
		if in.Action == enum.AgentActionSend && slices.ContainsFunc(turns, func(t turn) bool { return t.Status == inProgress }) {
			return wire.Event{}, native.ErrBusy
		}
		older, stable := visible(turns, target)
		if !stable {
			branch = emptyField
		}
		messages := slices.Concat(older, newer)
		page, err := native.History(in, branch, messages)
		if next == emptyField || page.Before != nil || (branch == emptyField && len(page.Messages) < len(messages)) {
			return page, err
		}
		if seen[next] {
			return wire.Event{}, native.ErrHistoryChanged
		}
		seen[next] = true
		p.Cursor = next
		if errors.Is(err, native.ErrHistoryChanged) && in.Before != emptyField {
			newer = nil
			continue
		}
		if err != nil {
			return wire.Event{}, err
		}
		newer = messages
	}
	return wire.Event{}, native.ErrOutputLimit
}

func visible(turns []turn, target native.Target) (messages []wire.Message, stable bool) {
	stable = true
	for _, t := range slices.Backward(turns) {
		group, ok := t.visibleMessages(target)
		stable = stable && ok
		messages = append(messages, group...)
	}
	return messages, stable
}

func (t turn) visibleMessages(target native.Target) (messages []wire.Message, stable bool) {
	stable = true
	scope := native.VisibleID(target.NativeID, t.ID)
	seen := map[string]bool{}
	for _, i := range t.Items {
		if i.hidden() && i.ID != emptyField {
			seen[i.ID] = true
		}
	}
	var assistant *wire.Message
	for _, i := range t.Items {
		if seen[i.ID] || i.hidden() {
			continue
		}
		if i.ID != emptyField {
			seen[i.ID] = true
		}
		m, ok := t.message(i)
		if i.Type == userMessage || !ok {
			if m.Text != emptyField {
				stable = stable && ok
				messages = append(messages, m)
				assistant = nil
			}
			continue
		}
		parts := i.parts(scope, target.CWD, false)
		if len(parts) == emptyList {
			continue
		}
		if assistant == nil {
			m.Role, m.Text = roleAssistant, emptyField
			messages = append(messages, m)
			assistant = &messages[len(messages)-lastMessageOffset]
		}
		assistant.Parts = append(assistant.Parts, parts...)
	}
	// 仅有一段正文的旧记录继续使用 v1 文本形式。
	for idx := range messages {
		m := &messages[idx]
		if len(m.Parts) == singlePart && m.Parts[firstPart].Type == enum.AgentPartText {
			m.Text, m.Parts = m.Parts[firstPart].Text, nil
		}
	}
	return messages, stable
}

func (t turn) message(i item) (wire.Message, bool) {
	role, text := i.visible()
	at := time.Unix(t.StartedAt, noNanoseconds).UTC()
	if i.StartedAtMS > unsetTimestamp {
		at = time.UnixMilli(i.StartedAtMS).UTC()
	}
	stable := t.ID != emptyField && i.ID != emptyField && !strings.ContainsRune(t.ID, invalidIDRune)
	// 旧记录缺少原生标识时仅供当前窗口显示，同一时刻的歧义由 History 拒绝。
	id := t.ID + idSeparator + i.ID
	if !stable {
		id = role + idSeparator + strconv.FormatInt(at.UnixMilli(), decimalBase)
	}
	return wire.Message{MessageID: id, Role: role, Text: text, CreatedAt: at}, stable
}
