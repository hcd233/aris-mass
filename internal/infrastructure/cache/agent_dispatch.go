package cache

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/logger"
	"go.uber.org/zap"
)

//go:embed agent_expire.lua
var expireLua string

//go:embed agent_submit.lua
var submitLua string

//go:embed agent_poll.lua
var pollLua string

var (
	submitScript = newAgentScript(submitLua)
	pollScript   = newAgentScript(pollLua)
)

type taskRecord struct {
	wire.TaskSummary
	CreatedMs int64 `json:"createdMs"`
	UpdatedMs int64 `json:"updatedMs"`
}

func taskSummary(data string) (wire.TaskSummary, error) {
	var record taskRecord
	if err := sonic.UnmarshalString(data, &record); err != nil {
		return wire.TaskSummary{}, ierr.ErrInternal
	}
	record.CreatedAt = time.UnixMilli(record.CreatedMs).UTC()
	record.UpdatedAt = time.UnixMilli(record.UpdatedMs).UTC()
	return record.TaskSummary, nil
}

func (s *AgentStore) Submit(ctx context.Context, a port.Actor, in wire.TaskInput) (wire.TaskSummary, error) {
	if err := command.ValidateSubmit(ctx, a, in); err != nil {
		return wire.TaskSummary{}, err
	}
	raw, err := sonic.Marshal(in)
	if err != nil {
		return wire.TaskSummary{}, ierr.ErrBadRequest
	}
	digest := sha256.Sum256(raw)
	keys := machineKeys(agentPrefix(a.UserID), in.MachineID)
	args := []string{agentSubmit, in.MachineID, in.TaskID, hex.EncodeToString(digest[:]), string(raw),
		in.Action, in.Harness, in.WorkspaceID, in.SessionID, strconv.Itoa(agentBudgetBytes)}
	for {
		out, err := s.agentRun(ctx, submitScript, keys, args)
		if err != nil {
			return wire.TaskSummary{}, err
		}
		if out[0] != agentPrune {
			return taskSummary(out[1])
		}
	}
}

func (s *AgentStore) Offline(ctx context.Context, a port.Actor, in wire.OfflineInput) (wire.OfflineResult, error) {
	if err := command.ValidateDevice(a, in.BootID); err != nil {
		return wire.OfflineResult{}, err
	}
	keys := machineKeys(agentPrefix(a.UserID), a.MachineID)
	args := []string{agentOffline, a.MachineID, in.BootID, strconv.FormatUint(uint64(a.APIKeyID), agentDecimal)}
	_, err := s.agentRun(ctx, pollScript, keys, args)
	return wire.OfflineResult{Offline: err == nil}, err
}

func (s *AgentStore) Poll(ctx context.Context, a port.Actor, in wire.PollInput) (wire.PollResult, error) {
	if err := command.ValidatePoll(a, in); err != nil {
		return wire.PollResult{}, err
	}
	raw, err := sonic.Marshal(in)
	if err != nil {
		return wire.PollResult{}, ierr.ErrBadRequest
	}
	digest := sha256.Sum256(raw)
	keys := machineKeys(agentPrefix(a.UserID), a.MachineID)
	keys = append(keys, fmt.Sprintf(constant.AgentRevokedKeyTemplate, a.UserID, a.APIKeyID))
	args := []string{agentPoll, a.MachineID, in.BootID, strconv.FormatUint(uint64(a.APIKeyID), agentDecimal),
		in.PollID, strconv.Itoa(in.Capacity), hex.EncodeToString(digest[:]), agentWait}
	phase := len(args) - 1
	args = append(args, in.ActiveTaskIDs...)

	// 等待时不长期占用共享 Redis 连接。截止时再检查一次队列并记住空结果。
	deadline := time.NewTimer(constant.AgentHeartbeatSeconds * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(agentPollCheck)
	defer ticker.Stop()
	for {
		out, err := s.agentRun(ctx, pollScript, keys, args)
		if err != nil {
			return wire.PollResult{}, err
		}
		if out[0] != agentWait {
			result, err := pollResult(out)
			if err == nil && result.Task != nil && out[5] != "" {
				delay, delayErr := strconv.ParseInt(out[5], agentDecimal, agentIntBits)
				depth, depthErr := strconv.Atoi(out[6])
				if delayErr == nil && depthErr == nil {
					logger.WithCtx(ctx).Info("[AgentStore] Task dispatched",
						zap.String("action", result.Task.Action), zap.Int64("dispatchMs", delay), zap.Int("queueDepth", depth))
				}
			}
			return result, err
		}
		select {
		case <-ctx.Done():
			return wire.PollResult{}, ctx.Err()
		case <-deadline.C:
			args[phase] = agentFinal
		case <-ticker.C:
		}
	}
}

func pollResult(out []string) (wire.PollResult, error) {
	now, revisions, err := agentClock(out)
	if err != nil {
		return wire.PollResult{}, err
	}
	result := wire.PollResult{ServerTime: now, CatalogRevisions: revisions, Leases: []wire.Lease{}}
	if out[4] != "" && sonic.UnmarshalString(out[4], &result.Task) != nil {
		return wire.PollResult{}, ierr.ErrInternal
	}
	for i := agentPollFields; i < len(out); i += 2 {
		ms, err := strconv.ParseInt(out[i+1], agentDecimal, agentIntBits)
		if err != nil {
			return wire.PollResult{}, ierr.ErrInternal
		}
		result.Leases = append(result.Leases, wire.Lease{TaskID: out[i], RemainingMs: ms})
	}
	return result, nil
}
