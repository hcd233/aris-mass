//go:build !darwin && !linux

package agent

import (
	"context"

	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func installPlatformService(_, _ string, _ []string) error {
	return ierr.New(ierr.ErrValidation, serviceInstallWarningZH)
}

func activatePlatformService(_ context.Context, _ string) (bool, error) {
	return false, nil
}
