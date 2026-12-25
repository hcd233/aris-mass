package api

import (
	"context"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func (c *AgentClient) Register(ctx context.Context, in wire.RegisterInput) (wire.RegisterResult, error) {
	out, err := postAgent[wire.RegisterResult](
		ctx,
		c,
		constant.ArisClientAgentRegisterPath,
		in,
	)
	hasIdentity := out.MachineID != emptyField && !out.ServerTime.IsZero()
	hasIntervals := out.HeartbeatSeconds >= minIntervalSeconds && out.OfflineSeconds >= minIntervalSeconds
	if err == nil && (!hasIdentity || !hasIntervals || out.CatalogRevisions == nil) {
		return wire.RegisterResult{}, ierr.ErrProxyResponse
	}
	return out, err
}

func (c *AgentClient) Report(ctx context.Context, in wire.ReportInput) (wire.ReportResult, error) {
	out, err := postAgent[wire.ReportResult](
		ctx,
		c,
		constant.ArisClientAgentReportPath,
		in,
	)
	// 重试已暂存的页时进度可能领先，只有齐页才确认发布。
	validProgress := out.NextPart > in.Part && out.NextPart <= in.Parts
	validCommit := out.Committed == (out.NextPart == in.Parts)
	if err == nil && (out.Generation != in.Generation || !validProgress || !validCommit) {
		return wire.ReportResult{}, ierr.ErrProxyResponse
	}
	return out, err
}

func (c *AgentClient) Poll(ctx context.Context, in wire.PollInput) (wire.PollResult, error) {
	out, err := postAgent[wire.PollResult](
		ctx,
		c,
		constant.ArisClientAgentPollPath,
		in,
	)
	if err == nil && (out.ServerTime.IsZero() || out.Leases == nil || out.CatalogRevisions == nil) {
		return wire.PollResult{}, ierr.ErrProxyResponse
	}
	if task := out.Task; task != nil {
		hasTarget := task.MachineID != emptyField && task.Harness != emptyField && task.WorkspaceID != emptyField
		if !hasTarget || task.TaskID == emptyField || task.Action == emptyField {
			return wire.PollResult{}, ierr.ErrProxyResponse
		}
	}
	return out, err
}

func (c *AgentClient) Event(ctx context.Context, in wire.EventInput) (wire.EventResult, error) {
	out, err := postAgent[wire.EventResult](
		ctx,
		c,
		constant.ArisClientAgentEventPath,
		in,
	)
	if err == nil && (out.AckSeq < firstAckSeq || out.State == emptyField) {
		return wire.EventResult{}, ierr.ErrProxyResponse
	}
	return out, err
}

func (c *AgentClient) Offline(ctx context.Context, in wire.OfflineInput) (wire.OfflineResult, error) {
	out, err := postAgent[wire.OfflineResult](
		ctx,
		c,
		constant.ArisClientAgentOfflinePath,
		in,
	)
	if err == nil && !out.Offline {
		return wire.OfflineResult{}, ierr.ErrProxyResponse
	}
	return out, err
}
