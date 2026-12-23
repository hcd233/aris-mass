package query

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func ValidateCatalog(actor port.Actor, in wire.CatalogQuery) error {
	if actor.UserID == 0 {
		return ierr.ErrUnauthorized
	}
	if in.Harness != enum.AgentHarnessCodex && in.Harness != enum.AgentHarnessPi {
		return ierr.ErrBadRequest
	}
	if len(in.MachineID) != hex.EncodedLen(sha256.Size) || strings.ToLower(in.MachineID) != in.MachineID {
		return ierr.ErrBadRequest
	}
	if _, err := hex.DecodeString(in.MachineID); err != nil {
		return ierr.ErrBadRequest
	}
	if in.CatalogID == "" || in.Part < 0 || in.Part >= constant.AgentMaxParts {
		return ierr.ErrBadRequest
	}
	return nil
}
