package command

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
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
	id, err := uuid.Parse(in.TaskID)
	if err != nil || len(in.TaskID) != uuidLength || id.Version() != randomUUIDVersion || id.Variant() != uuid.RFC4122 {
		return ierr.ErrBadRequest
	}
	if len(in.Events) == 0 || len(in.Events) > maxEventCount {
		return ierr.ErrBadRequest
	}
	for i, e := range in.Events {
		if e.Seq < 1 || !validEvent(e) {
			return ierr.ErrBadRequest
		}
		if i > 0 && e.Seq != in.Events[i-1].Seq+1 {
			return ierr.ErrResourceLocked
		}
	}
	if raw, err := sonic.Marshal(in); err != nil || len(raw) > constant.AgentMaxPageBytes {
		return ierr.ErrBadRequest
	}
	return nil
}

func validEvent(e wire.Event) bool {
	// 消去当前类型允许的字段，任何剩余字段都不能写入回放。
	switch e.Type {
	case enum.AgentEventHistory:
		if !validHistory(e) {
			return false
		}
		e.Messages, e.Before = nil, nil
	case enum.AgentEventUser, enum.AgentEventDelta:
		if e.Type == enum.AgentEventUser {
			if e.CreatedAt == nil || e.CreatedAt.IsZero() || strings.TrimSpace(e.Text) == "" || len(e.Text) > maxTextBytes {
				return false
			}
			e.CreatedAt = nil
		}
		if !validEventID(e.MessageID) || e.Text == "" || !utf8.ValidString(e.Text) {
			return false
		}
		e.MessageID, e.Text = "", ""
	case enum.AgentEventTool:
		if !validEventID(e.ToolID) || !validToolName(e.Name) {
			return false
		}
		if e.Phase != phaseStarted && e.Phase != phaseFinished && e.Phase != phaseFailed {
			return false
		}
		e.ToolID, e.Name, e.Phase = "", "", ""
	case enum.AgentEventBound, enum.AgentEventDone:
		if !validID(e.SessionID) || e.Title != "" && !validTitle(e.Title) {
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
	return e.Messages == nil && e.Before == nil && e.CreatedAt == nil && e.SessionID == "" && e.Title == "" &&
		e.MessageID == "" && e.Text == "" && e.ToolID == "" && e.Name == "" && e.Phase == "" && e.Reason == ""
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

func validHistory(e wire.Event) bool {
	if e.Messages == nil || len(e.Messages) > maxHistoryCount {
		return false
	}
	if e.Before != nil && (!validEventID(*e.Before) || strings.ContainsAny(*e.Before, pathSeparators)) {
		return false
	}
	seen := map[string]bool{}
	for i, m := range e.Messages {
		if m.Role != roleUser && m.Role != roleAssistant || !validEventID(m.MessageID) || seen[m.MessageID] {
			return false
		}
		if m.Text == "" || !utf8.ValidString(m.Text) || m.CreatedAt.IsZero() || i > 0 && m.CreatedAt.Before(e.Messages[i-1].CreatedAt) {
			return false
		}
		seen[m.MessageID] = true
	}
	raw, err := sonic.Marshal(e)
	return err == nil && len(raw) <= maxHistoryBytes
}
