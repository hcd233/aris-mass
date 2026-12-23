package port

import (
	"bufio"
	"context"
	"time"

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
	Submit(context.Context, Actor, wire.TaskInput) (wire.TaskSummary, error)
	Poll(context.Context, Actor, wire.PollInput) (wire.PollResult, error)
	Append(context.Context, Actor, wire.EventInput) (wire.EventResult, error)
	Offline(context.Context, Actor, wire.OfflineInput) (wire.OfflineResult, error)
	Task(context.Context, Actor, string) (wire.TaskSummary, error)
	Latest(context.Context, Actor, wire.Target) (*wire.TaskSummary, error)
	AcquireReader(context.Context, Actor, wire.StreamQuery, time.Duration) (func(), error)
	// Read 返回一批连续记录。等待超时返回空切片，已读完终态返回 nil。
	Read(context.Context, Actor, wire.StreamQuery) ([]wire.StreamEvent, error)
}

// Subscription 在握手通过后交给流写入器。写入器安装失败时须主动关闭。
type Subscription interface {
	Write(context.Context, *bufio.Writer) error
	// Progress 仅在 Write 返回后读取最后一次完整刷新进度。
	Progress() (lastSeq int64, reason string)
	Close()
}

type Subscriber interface {
	Subscribe(context.Context, Actor, wire.StreamQuery) (Subscription, error)
}
