package query

import (
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func ValidateStream(actor port.Actor, in wire.StreamQuery) error {
	if actor.UserID == 0 {
		return ierr.ErrUnauthorized
	}
	if !wire.ValidTaskID(in.ID) || in.After < 0 {
		return ierr.ErrBadRequest
	}
	return nil
}

func ValidateLatest(actor port.Actor, target wire.Target) error {
	if err := validateMachine(actor, target.MachineID, target.Harness); err != nil {
		return err
	}
	if !wire.ValidID(target.WorkspaceID) || !wire.ValidID(target.SessionID) {
		return ierr.ErrBadRequest
	}
	return nil
}

func validateMachine(actor port.Actor, machineID, harness string) error {
	if actor.UserID == 0 {
		return ierr.ErrUnauthorized
	}
	if !wire.ValidID(machineID) || (harness != enum.AgentHarnessCodex && harness != enum.AgentHarnessPi) {
		return ierr.ErrBadRequest
	}
	return nil
}
