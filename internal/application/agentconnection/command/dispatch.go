package command

import (
	"context"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func ValidateSubmit(ctx context.Context, actor port.Actor, in wire.TaskInput) error {
	if actor.UserID == 0 {
		return ierr.ErrUnauthorized
	}
	return ValidateTask(ctx, in)
}

func ValidatePoll(actor port.Actor, in wire.PollInput) error {
	if err := ValidateDevice(actor, in.BootID); err != nil {
		return err
	}
	poll, err := uuid.Parse(in.PollID)
	if err != nil || poll == uuid.Nil || poll.String() != in.PollID ||
		in.Capacity < 0 || in.Capacity > maxRunningTasks || len(in.ActiveTaskIDs) > maxRunningTasks {
		return ierr.ErrBadRequest
	}
	seen := map[string]bool{}
	for _, id := range in.ActiveTaskIDs {
		task, err := uuid.Parse(id)
		if err != nil || len(id) != uuidLength || task.Version() != randomUUIDVersion || task.Variant() != uuid.RFC4122 || seen[id] {
			return ierr.ErrBadRequest
		}
		seen[id] = true
	}
	return nil
}
