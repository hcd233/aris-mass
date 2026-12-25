package command

import (
	"strings"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func ValidateDevice(actor port.Actor, boot string) error {
	if actor.UserID == 0 || actor.APIKeyID == 0 || !wire.ValidID(actor.MachineID) {
		return ierr.ErrUnauthorized
	}
	id, err := uuid.Parse(boot)
	if err != nil || id == uuid.Nil || id.String() != boot {
		return ierr.ErrBadRequest
	}
	return nil
}

func ValidateRegister(actor port.Actor, in wire.RegisterInput) error {
	if err := ValidateDevice(actor, in.BootID); err != nil {
		return err
	}
	supported := in.ProtocolVersion == constant.AgentProtocolV1 || in.ProtocolVersion == constant.AgentProtocolV2
	if !supported || strings.TrimSpace(in.Name) == "" || in.OS == "" || in.Arch == "" || in.Version == "" {
		return ierr.ErrBadRequest
	}
	return nil
}

func validCapabilities(actions []string, session bool) bool {
	if actions == nil {
		return false
	}
	seen := map[string]bool{}
	for _, action := range actions {
		if seen[action] {
			return false
		}
		seen[action] = true
		switch action {
		case enum.AgentActionHistory, enum.AgentActionSend, enum.AgentActionRename, enum.AgentActionArchive:
		case enum.AgentActionCreate:
			if session {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func ValidateReport(actor port.Actor, in wire.ReportInput) error {
	if err := ValidateDevice(actor, in.BootID); err != nil {
		return err
	}
	if in.Harness != enum.AgentHarnessCodex && in.Harness != enum.AgentHarnessPi {
		return ierr.ErrBadRequest
	}
	if in.Generation <= 0 || in.BaseRevision < 0 || in.Part < 0 || in.Part >= in.Parts || in.Parts > constant.AgentMaxParts {
		return ierr.ErrBadRequest
	}
	if in.Workspaces == nil || in.Sessions == nil || !validCapabilities(in.Capabilities, false) {
		return ierr.ErrBadRequest
	}
	if !in.ModelSelection && len(in.Models) != 0 {
		return ierr.ErrBadRequest
	}
	switch in.Status {
	case enum.AgentStatusReady:
	case enum.AgentStatusDegraded, enum.AgentStatusMissing:
		if in.Parts != 1 || len(in.Workspaces)+len(in.Sessions) != 0 || in.ModelSelection {
			return ierr.ErrBadRequest
		}
	default:
		return ierr.ErrBadRequest
	}
	seen := make(map[string]bool, len(in.Models))
	for _, model := range in.Models {
		if seen[model.Key] || !model.Valid() {
			return ierr.ErrBadRequest
		}
		seen[model.Key] = true
	}
	for _, w := range in.Workspaces {
		if !wire.ValidID(w.WorkspaceID) || strings.TrimSpace(w.Path) == "" {
			return ierr.ErrBadRequest
		}
	}
	for _, s := range in.Sessions {
		if !wire.ValidID(s.WorkspaceID) || !wire.ValidID(s.SessionID) || s.UpdatedAt.IsZero() ||
			strings.TrimSpace(s.Title) == "" || !validCapabilities(s.Capabilities, true) ||
			!wire.ValidSelection(s.ModelKey, s.Effort, s.FollowNative) {
			return ierr.ErrBadRequest
		}
	}
	return nil
}

// CatalogMembers 只在已收齐全部页后检查目录引用，允许子记录先到。
func CatalogMembers(pages []wire.CatalogPage) (dirs map[string]wire.Workspace, sessions map[string]wire.Session, err error) {
	dirs = map[string]wire.Workspace{}
	sessions = map[string]wire.Session{}
	models := map[string]bool{}
	for _, p := range pages {
		for _, model := range p.Models {
			if models[model.Key] {
				return nil, nil, ierr.ErrBadRequest
			}
			models[model.Key] = true
		}
		for _, w := range p.Workspaces {
			if _, exists := dirs[w.WorkspaceID]; exists {
				return nil, nil, ierr.ErrBadRequest
			}
			dirs[w.WorkspaceID] = w
		}
		for _, s := range p.Sessions {
			if _, exists := sessions[s.SessionID]; exists {
				return nil, nil, ierr.ErrBadRequest
			}
			sessions[s.SessionID] = s
		}
	}
	for _, s := range sessions {
		if _, exists := dirs[s.WorkspaceID]; !exists {
			return nil, nil, ierr.ErrBadRequest
		}
	}
	return dirs, sessions, nil
}
