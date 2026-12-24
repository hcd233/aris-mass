package cache

import (
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/redis/go-redis/v9"
)

//go:embed agent_event.lua
var eventLua string

var eventScript = redis.NewScript(expireLua + eventLua)

// Append 确认连续事件。涉及清单变更时按脚本给出的版本重试，终态和新视图一起生效。
func (s *AgentStore) Append(ctx context.Context, a port.Actor, in wire.EventInput) (wire.EventResult, error) {
	var result wire.EventResult
	if err := command.ValidateEvent(a, in); err != nil {
		return result, err
	}
	prefix := agentPrefix(a.UserID)
	keys := machineKeys(prefix, a.MachineID)
	args, err := eventArgs(a, in)
	if err != nil {
		return result, err
	}
	for {
		out, err := s.agentRun(ctx, eventScript, keys, args)
		if err != nil {
			return result, err
		}
		switch out[0] {
		case agentPatch:
			catalogID := uuid.NewString()
			if err := patchCatalog(out, catalogID, args[agentPatchStart:agentPatchEnd]); err != nil {
				return result, err
			}
			key := fmt.Sprintf(constant.AgentCatalogKeyTemplate, prefix, a.MachineID, out[2], catalogID)
			keys = append(machineKeys(prefix, a.MachineID), key)
		case agentPrune:
			args = args[:5]
			args[0] = agentPrune
		default:
			ack, err := strconv.ParseInt(out[1], agentDecimal, agentIntBits)
			if err != nil {
				return result, ierr.ErrInternal
			}
			return wire.EventResult{AckSeq: ack, State: out[2]}, nil
		}
	}
}

func eventArgs(a port.Actor, in wire.EventInput) ([]string, error) {
	args := []string{agentEvent, a.MachineID, in.BootID, strconv.FormatUint(uint64(a.APIKeyID), agentDecimal),
		in.TaskID, strconv.Itoa(agentReplayBytes), strconv.Itoa(agentReplayCount), "",
		// 版本、摘要、目标页、会话索引和页码由 patchCatalog 在写操作完成时填充。
		"", "", "", "", ""}
	batch := sha256.New()
	for _, event := range in.Events {
		if event.CreatedAt != nil {
			at := event.CreatedAt.UTC()
			event.CreatedAt = &at
		}
		if event.Messages != nil {
			event.Messages = slices.Clone(event.Messages)
			for i := range event.Messages {
				event.Messages[i].CreatedAt = event.Messages[i].CreatedAt.UTC()
			}
		}
		data, err := sonic.MarshalString(wire.StreamEvent{TaskID: in.TaskID, Event: event})
		if err != nil {
			return nil, ierr.ErrBadRequest
		}
		digest := sha256.Sum256([]byte(data))
		batch.Write(digest[:])
		args = append(args, strconv.FormatInt(event.Seq, agentDecimal), event.Type, event.SessionID, event.Reason,
			strings.TrimSpace(event.Title), string(digest[:]), data, event.MessageID)
	}
	args[agentPatchStart-1] = string(batch.Sum(nil))
	return args, nil
}

// patchCatalog 只处理目标页，保持空数组和其他会话原样。下一轮完整快照会直接替换本版本。
func patchCatalog(out []string, catalogID string, patch []string) error {
	action, workspace, session := out[1], out[3], out[4]
	var h wire.Harness
	var page wire.CatalogPage
	now, err := strconv.ParseInt(out[9], agentDecimal, agentIntBits)
	if err != nil || sonic.UnmarshalString(out[6], &h) != nil || sonic.UnmarshalString(out[7], &page) != nil {
		return ierr.ErrInternal
	}
	h.CatalogID = catalogID
	index := slices.IndexFunc(page.Sessions, func(s wire.Session) bool { return s.SessionID == session })
	if index >= 0 && page.Sessions[index].WorkspaceID != workspace {
		return ierr.ErrResourceLocked
	}
	if index < 0 && action == enum.AgentActionCreate && out[10] == agentPresent {
		index = len(page.Sessions)
		// 新会话的能力需要等 CLI 重扫确认。
		page.Sessions = append(page.Sessions, wire.Session{
			SessionID: session, WorkspaceID: workspace, Capabilities: []string{},
		})
		h.SessionCount++
	}
	patch[3] = ""
	switch {
	case index < 0:
		// 并发重扫已移除的会话不能因 send 或 rename 再次出现。
	case action == enum.AgentActionArchive:
		page.Sessions = slices.Delete(page.Sessions, index, index+1)
		h.SessionCount--
	default:
		item := &page.Sessions[index]
		item.Title = cmp.Or(out[8], item.Title, agentFallbackTitle)
		item.UpdatedAt = time.UnixMilli(now).UTC()
		patch[3], err = sonic.MarshalString(item)
		if err != nil {
			return ierr.ErrInternal
		}
	}
	patch[0], patch[4] = out[5], strconv.Itoa(page.Part)
	patch[1], err = sonic.MarshalString(h)
	if err != nil {
		return ierr.ErrInternal
	}
	patch[2], err = sonic.MarshalString(page)
	if err != nil {
		return ierr.ErrInternal
	}
	return nil
}
