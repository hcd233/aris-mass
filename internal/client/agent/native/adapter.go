// Package native 隔离本机工具句柄与对外发布的元数据。
package native

import (
	"context"
	"os"
	"time"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

type Adapter interface {
	// 启动目录丢失或变更时 cwd 为空，扫描只能使用安全的本机工作目录。
	Scan(ctx context.Context, cwd string) (Snapshot, error)
	// Run 通过 emit 发送不带序号的事件，回调出错时停止生成。
	Run(ctx context.Context, target Target, in wire.TaskInput, emit func(wire.Event) error) error
}

// Snapshot 只在本机使用。扫描中断返回错误，候选记录全部损坏用 degraded，缺少工具用 missing。
type Snapshot struct {
	Status         string
	Version        string
	Binary         string `json:"-"`
	Capabilities   []string
	ModelSelection bool
	Models         []Model   `json:"-"`
	Sessions       []Session `json:"-"`
	Skipped        int       `json:"-"` // 本轮跳过的损坏记录数，不包含正常筛除的条目。
}

// Session 只接收显式标题与已探测的能力。Pi 需附读取头部的同一文件身份。
type Session struct {
	ID       string `json:"-"`
	CWD      string
	File     string      `json:"-"`
	FileInfo os.FileInfo `json:"-"`
	Title    string
	// 仅上报原生会话已确认的设置，不填充全局默认。
	ModelKey     string
	Effort       string
	UpdatedAt    time.Time
	Busy         bool
	Capabilities []string
}
