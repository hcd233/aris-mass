package command

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ValidateEvent 校验整个批次的协议字段。与已确认事件和目标相关的检查留到原子追加时执行。
func ValidateEvent(actor port.Actor, in wire.EventInput) error {
	if err := ValidateDevice(actor, in.BootID); err != nil {
		return err
	}
	if !wire.ValidTaskID(in.TaskID) {
		return ierr.ErrBadRequest
	}
	if len(in.Events) == 0 || len(in.Events) > maxEventCount {
		return ierr.ErrBadRequest
	}
	type partKey struct{ messageID, partID string }
	reasoningBytes := map[partKey]int{}
	for i, e := range in.Events {
		if e.Seq < 1 || !validEvent(e) {
			return ierr.ErrBadRequest
		}
		if i > 0 && e.Seq != in.Events[i-1].Seq+1 {
			return ierr.ErrResourceLocked
		}
		if p := e.Part; p != nil && p.Type == enum.AgentPartReasoning {
			key := partKey{messageID: e.MessageID, partID: p.ID}
			size := len(p.Text)
			if e.Op == enum.AgentOpAppend {
				size += reasoningBytes[key]
			}
			if size > maxDetailBytes {
				return ierr.ErrBadRequest
			}
			reasoningBytes[key] = size
		}
	}
	if raw, err := sonic.Marshal(in); err != nil || len(raw) > constant.AgentMaxPageBytes {
		return ierr.ErrBadRequest
	}
	return nil
}

func validEvent(e wire.Event) bool {
	if e.RoutedModel != "" {
		terminal := e.Type == enum.AgentEventDone || e.Type == enum.AgentEventError
		if !terminal || !wire.ValidModelName(e.RoutedModel) {
			return false
		}
	}
	// 消去当前类型允许的字段，任何剩余字段都不能写入回放。
	switch e.Type {
	case enum.AgentEventHistory:
		if !validHistory(e) {
			return false
		}
		e.Messages, e.Before = nil, nil
	case enum.AgentEventUser, enum.AgentEventDelta:
		if !validTextEvent(e) {
			return false
		}
		e.MessageID, e.Text, e.CreatedAt = "", "", nil
	case enum.AgentEventPart:
		if !validEventID(e.MessageID) || e.Part == nil || !validPart(*e.Part, e.Op) {
			return false
		}
		e.MessageID, e.Part, e.Op = "", nil, ""
	case enum.AgentEventTool:
		if !validToolEvent(e) {
			return false
		}
		e.ToolID, e.Name, e.Phase = "", "", ""
	case enum.AgentEventBound, enum.AgentEventDone:
		if !wire.ValidID(e.SessionID) || e.Title != "" && !wire.ValidTitle(e.Title) {
			return false
		}
		e.SessionID, e.Title = "", ""
	case enum.AgentEventError:
		switch e.Reason {
		case enum.AgentReasonInterrupted, enum.AgentReasonTargetChanged, enum.AgentReasonBusy,
			enum.AgentReasonUnsupported, enum.AgentReasonApprovalRequired, enum.AgentReasonNativeError,
			enum.AgentReasonOutputLimit, enum.AgentReasonHistoryChanged:
			e.Reason = ""
		default:
			return false
		}
	default:
		return false
	}
	return e.Part == nil && e.Op == "" && e.Messages == nil && e.Before == nil && e.CreatedAt == nil &&
		e.SessionID == "" && e.Title == "" &&
		e.MessageID == "" && e.Text == "" && e.ToolID == "" && e.Name == "" && e.Phase == "" && e.Reason == ""
}

func validTextEvent(e wire.Event) bool {
	if !validEventID(e.MessageID) {
		return false
	}
	if e.Type == enum.AgentEventUser {
		return e.CreatedAt != nil && !e.CreatedAt.IsZero() && wire.ValidPrompt(e.Text)
	}
	return e.CreatedAt == nil && e.Text != "" && utf8.ValidString(e.Text)
}

func validToolEvent(e wire.Event) bool {
	validPhase := e.Phase == phaseStarted || e.Phase == phaseFinished || e.Phase == phaseFailed
	return validPhase && validEventID(e.ToolID) && validToolName(e.Name)
}

func validEventID(id string) bool {
	return strings.TrimSpace(id) != "" && utf8.ValidString(id) && strings.IndexFunc(id, unicode.IsControl) < 0
}

func validToolName(name string) bool {
	if name == "" || len(name) > maxToolNameBytes {
		return false
	}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func validDetail(s *string) bool {
	return s == nil || len(*s) <= maxDetailBytes && utf8.ValidString(*s)
}

func validPart(p wire.Part, op string) bool {
	if !validEventID(p.ID) || op != enum.AgentOpAppend && op != enum.AgentOpPut {
		return false
	}
	if p.Type == enum.AgentPartTool {
		if op != enum.AgentOpPut || p.Text != "" || p.Summary || !validEventID(p.CallID) || !validToolName(p.Name) {
			return false
		}
		finished := p.Phase == phaseFinished || p.Phase == phaseFailed
		if !finished && (p.Phase != phaseStarted || p.Output != nil) {
			return false
		}
		return validDetail(p.Input) && validDetail(p.Output)
	}
	hasToolFields := p.CallID != "" || p.Name != "" || p.Phase != "" || p.Input != nil || p.Output != nil || p.Redacted
	if hasToolFields || p.Text == "" || !utf8.ValidString(p.Text) {
		return false
	}
	switch p.Type {
	case enum.AgentPartText:
		return !p.Summary && !p.Truncated
	case enum.AgentPartReasoning:
		return len(p.Text) <= maxDetailBytes
	default:
		return false
	}
}

func validMessage(m wire.Message) bool {
	if m.Parts == nil {
		return m.Text != "" && utf8.ValidString(m.Text)
	}
	if m.Text != "" || len(m.Parts) == 0 {
		return false
	}
	seen := make(map[string]bool, len(m.Parts))
	for _, part := range m.Parts {
		if m.Role == roleUser && part.Type != enum.AgentPartText {
			return false
		}
		if seen[part.ID] || !validPart(part, enum.AgentOpPut) {
			return false
		}
		seen[part.ID] = true
	}
	return true
}

func validHistory(e wire.Event) bool {
	if e.Messages == nil || len(e.Messages) > maxHistoryCount {
		return false
	}
	if e.Before != nil && !wire.ValidBefore(*e.Before) {
		return false
	}
	seen := map[string]bool{}
	for i, m := range e.Messages {
		if m.Role != roleUser && m.Role != roleAssistant || !validEventID(m.MessageID) || seen[m.MessageID] {
			return false
		}
		if !validMessage(m) || m.CreatedAt.IsZero() || i > 0 && m.CreatedAt.Before(e.Messages[i-1].CreatedAt) {
			return false
		}
		seen[m.MessageID] = true
	}
	raw, err := sonic.Marshal(e)
	return err == nil && len(raw) <= maxHistoryBytes
}
