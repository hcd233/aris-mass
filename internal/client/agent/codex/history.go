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

type part struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type item struct {
	Type        string                 `json:"type"`
	ID          string                 `json:"id"`
	Text        string                 `json:"text"`
	StartedAtMS int64                  `json:"startedAtMs"`
	Content     sonic.NoCopyRawMessage `json:"content"`
	Moderation  *moderation            `json:"moderation"`
}

type moderation struct {
	Display struct {
		Mode string `json:"mode"`
	} `json:"display"`
}

func (i item) hidden() bool {
	return i.Type == agentMessage && i.Moderation != nil && i.Moderation.Display.Mode != show
}

func (i item) visible() (role, text string) {
	switch i.Type {
	case agentMessage:
		if i.hidden() {
			return "", ""
		}
		return roleAssistant, i.Text
	case userMessage:
		var parts []part
		if sonic.Unmarshal(i.Content, &parts) != nil {
			return "", ""
		}
		var body strings.Builder
		for _, part := range parts {
			if part.Type == textType {
				body.WriteString(part.Text)
			}
		}
		return roleUser, body.String()
	}
	return "", ""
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
		return native.ErrUnsupported
	}
	page, err := r.history(ctx, in, target.NativeID)
	if err != nil {
		return err
	}
	return emit(page)
}

func (r *rpc) turns(ctx context.Context, p parameters) (turns []turn, next string, err error) {
	p.ItemsView, p.SortDirection = full, descending
	result, err := r.call(ctx, turnsList, p)
	if err != nil {
		return nil, "", err
	}
	if sonic.Unmarshal(result.Data, &turns) != nil || turns == nil {
		return nil, "", native.ErrUnsupported
	}
	for _, t := range turns {
		if t.ItemsView != full {
			return nil, "", native.ErrUnsupported
		}
	}
	return turns, result.Next, nil
}

// Codex 的轮次倒序，轮内条目正序。跳过锚点之后的整页，取够一页可见消息即停止。
func (r *rpc) history(ctx context.Context, in wire.TaskInput, id string) (wire.Event, error) {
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
		older, stable := visible(turns)
		if !stable {
			branch = ""
		}
		messages := slices.Concat(older, newer)
		page, err := native.History(in, branch, messages)
		if next == "" || page.Before != nil || (branch == "" && len(page.Messages) < len(messages)) {
			return page, err
		}
		if seen[next] {
			return wire.Event{}, native.ErrHistoryChanged
		}
		seen[next] = true
		p.Cursor = next
		if errors.Is(err, native.ErrHistoryChanged) && in.Before != "" {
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

func visible(turns []turn) (messages []wire.Message, stable bool) {
	stable = true
	for _, t := range slices.Backward(turns) {
		for _, i := range t.Items {
			m, ok := t.message(i)
			if m.Text == "" {
				continue
			}
			stable = stable && ok
			messages = append(messages, m)
		}
	}
	return messages, stable
}

func (t turn) message(i item) (wire.Message, bool) {
	role, text := i.visible()
	at := time.Unix(t.StartedAt, 0).UTC()
	if i.StartedAtMS > 0 {
		at = time.UnixMilli(i.StartedAtMS).UTC()
	}
	stable := t.ID != "" && i.ID != "" && !strings.ContainsRune(t.ID, 0)
	// 旧记录缺少原生标识时仅供当前窗口显示，同一时刻的歧义由 History 拒绝。
	id := t.ID + "\x00" + i.ID
	if !stable {
		id = role + "\x00" + strconv.FormatInt(at.UnixMilli(), 10)
	}
	return wire.Message{MessageID: id, Role: role, Text: text, CreatedAt: at}, stable
}
