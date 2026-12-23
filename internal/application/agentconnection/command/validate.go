package command

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ValidateTask 仅验证协议字段，目标的归属和实时状态由提交时的原子检查确定。
func ValidateTask(_ context.Context, in agentwire.TaskInput) error {
	id, err := uuid.Parse(in.TaskID)
	if err != nil || len(in.TaskID) != uuidLength || id.Version() != randomUUIDVersion || id.Variant() != uuid.RFC4122 {
		return ierr.ErrBadRequest
	}
	if !validID(in.MachineID) || !validID(in.WorkspaceID) ||
		(in.Harness != enum.AgentHarnessCodex && in.Harness != enum.AgentHarnessPi) {
		return ierr.ErrBadRequest
	}
	if in.Action == enum.AgentActionCreate {
		if in.SessionID != "" {
			return ierr.ErrBadRequest
		}
	} else if !validID(in.SessionID) {
		return ierr.ErrBadRequest
	}

	if in.Before != "" && (in.Action != enum.AgentActionHistory ||
		strings.ContainsAny(in.Before, pathSeparators) || strings.TrimSpace(in.Before) == "" ||
		strings.IndexFunc(in.Before, unicode.IsControl) >= 0) {
		return ierr.ErrBadRequest
	}
	if in.Title != "" && !validTitle(in.Title) {
		return ierr.ErrBadRequest
	}

	var valid bool
	switch in.Action {
	case enum.AgentActionHistory, enum.AgentActionArchive:
		valid = in.Text == "" && in.Title == ""
	case enum.AgentActionCreate, enum.AgentActionSend:
		valid = (in.Action == enum.AgentActionCreate || in.Title == "") &&
			len(in.Text) <= maxTextBytes && utf8.ValidString(in.Text) && strings.TrimSpace(in.Text) != ""
	case enum.AgentActionRename:
		valid = in.Text == "" && in.Title != ""
	}
	if !valid {
		return ierr.ErrBadRequest
	}
	return nil
}

func validTitle(title string) bool {
	trimmed := strings.TrimSpace(title)
	return trimmed != "" && utf8.ValidString(title) && utf8.RuneCountInString(trimmed) <= maxTitleRunes &&
		strings.IndexFunc(title, unicode.IsControl) < 0
}

func validID(id string) bool {
	if len(id) != digestLength {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
