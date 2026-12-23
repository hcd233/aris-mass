package port

import (
	"context"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

// Actor 仅由鉴权上下文与设备凭据派生。Web 请求只使用 UserID。
type Actor struct {
	UserID    uint
	APIKeyID  uint
	MachineID string
}

type Store interface {
	Register(context.Context, Actor, wire.RegisterInput) (wire.RegisterResult, error)
	Report(context.Context, Actor, wire.ReportInput) (wire.ReportResult, error)
	Machines(context.Context, Actor) (wire.MachineList, error)
	Catalog(context.Context, Actor, wire.CatalogQuery) (wire.CatalogPage, error)
}
