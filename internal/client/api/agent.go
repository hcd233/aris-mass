package api

import (
	"context"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func (c *AgentClient) Register(ctx context.Context, in wire.RegisterInput) (wire.RegisterResult, error) {
	out, traceID, err := postAgent[wire.RegisterResult](
		ctx,
		c,
		constant.ArisClientAgentRegisterPath,
		in,
	)
	hasIdentity := out.MachineID != emptyField && !out.ServerTime.IsZero()
	hasIntervals := out.HeartbeatSeconds >= minIntervalSeconds && out.OfflineSeconds >= minIntervalSeconds
	if err == nil && (!hasIdentity || !hasIntervals || out.CatalogRevisions == nil) {
		return wire.RegisterResult{}, withAgentTrace(ierr.ErrProxyResponse, traceID)
	}
	return out, withAgentTrace(err, traceID)
}

func (c *AgentClient) Report(ctx context.Context, in wire.ReportInput) (wire.ReportResult, error) {
	out, traceID, err := postAgent[wire.ReportResult](
		ctx,
		c,
		constant.ArisClientAgentReportPath,
		in,
	)
	// 重试已暂存的页时进度可能领先，只有齐页才确认发布。
	validProgress := out.NextPart > in.Part && out.NextPart <= in.Parts
	validCommit := out.Committed == (out.NextPart == in.Parts)
	if err == nil && (out.Generation != in.Generation || !validProgress || !validCommit) {
		return wire.ReportResult{}, withAgentTrace(ierr.ErrProxyResponse, traceID)
	}
	return out, withAgentTrace(err, traceID)
}

func (c *AgentClient) Poll(ctx context.Context, in wire.PollInput) (wire.PollResult, error) {
	out, traceID, err := postAgent[wire.PollResult](
		ctx,
		c,
		constant.ArisClientAgentPollPath,
		in,
	)
	if err == nil && (out.ServerTime.IsZero() || out.Leases == nil || out.CatalogRevisions == nil) {
		return wire.PollResult{}, withAgentTrace(ierr.ErrProxyResponse, traceID)
	}
	if task := out.Task; task != nil {
		hasTarget := task.MachineID != emptyField && task.Harness != emptyField && task.WorkspaceID != emptyField
		if !hasTarget || task.TaskID == emptyField || task.Action == emptyField {
			return wire.PollResult{}, withAgentTrace(ierr.ErrProxyResponse, traceID)
		}
	}
	return out, withAgentTrace(err, traceID)
}

// EventReceipt 只在本机保留响应编号，直到 Outbox 用完整批次校验回执。
// 查证时请求只发一个前缀，但服务器可能确认更多已收事件。
type EventReceipt struct {
	wire.EventResult
	traceID string
}

func (r EventReceipt) InvalidResponse() error {
	return withAgentTrace(ierr.ErrProxyResponse, r.traceID)
}

func (c *AgentClient) Event(ctx context.Context, in wire.EventInput) (EventReceipt, error) {
	out, traceID, err := postAgent[wire.EventResult](
		ctx,
		c,
		constant.ArisClientAgentEventPath,
		in,
	)
	if err != nil {
		return EventReceipt{}, withAgentTrace(err, traceID)
	}
	if out.AckSeq < firstAckSeq || out.State == emptyField {
		return EventReceipt{}, withAgentTrace(ierr.ErrProxyResponse, traceID)
	}
	return EventReceipt{EventResult: out, traceID: traceID}, nil
}

func (c *AgentClient) Offline(ctx context.Context, in wire.OfflineInput) (wire.OfflineResult, error) {
	out, traceID, err := postAgent[wire.OfflineResult](
		ctx,
		c,
		constant.ArisClientAgentOfflinePath,
		in,
	)
	if err == nil && !out.Offline {
		return wire.OfflineResult{}, withAgentTrace(ierr.ErrProxyResponse, traceID)
	}
	return out, withAgentTrace(err, traceID)
}
