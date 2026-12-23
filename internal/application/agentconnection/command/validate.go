package command

import (
	"context"

	"github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ValidateTask 仅验证协议字段，目标的归属和实时状态由提交时的原子检查确定。
func ValidateTask(_ context.Context, in agentwire.TaskInput) error {
	if !in.Valid() {
		return ierr.ErrBadRequest
	}
	return nil
}
