package query

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func ValidateStream(actor port.Actor, in wire.StreamQuery) error {
	if actor.UserID == 0 {
		return ierr.ErrUnauthorized
	}
	id, err := uuid.Parse(in.ID)
	if err != nil || len(in.ID) != taskUUIDLength || id.Version() != taskUUIDVersion || id.Variant() != uuid.RFC4122 || in.After < 0 {
		return ierr.ErrBadRequest
	}
	return nil
}

func ValidateLatest(actor port.Actor, target wire.Target) error {
	if err := validateMachine(actor, target.MachineID, target.Harness); err != nil {
		return err
	}
	if !validTargetID(target.WorkspaceID) || !validTargetID(target.SessionID) {
		return ierr.ErrBadRequest
	}
	return nil
}

func validateMachine(actor port.Actor, machineID, harness string) error {
	if actor.UserID == 0 {
		return ierr.ErrUnauthorized
	}
	if !validTargetID(machineID) || (harness != enum.AgentHarnessCodex && harness != enum.AgentHarnessPi) {
		return ierr.ErrBadRequest
	}
	return nil
}

func validTargetID(id string) bool {
	if len(id) != hex.EncodedLen(sha256.Size) || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
