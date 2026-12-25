package cache

import (
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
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
			key := fmt.Sprintf(constant.AgentCatalogKeyTemplate, prefix, a.MachineID, out[2], catalogID)
			patch := args[agentPatchStart:agentPatchEnd]
			if err := s.patchCatalog(ctx, out, catalogID, key, patch); err != nil {
				// 读取溢出页时可能恰逢另一会话将旧键改名。仅确认换版后从头重验批次。
				if errors.Is(err, ierr.ErrResourceLocked) {
					current, readErr := s.client.HGet(ctx, keys[1], out[2]+":catalog").Result()
					if readErr == nil && current != out[5] {
						clear(patch)
						continue
					}
				}
				return result, err
			}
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

// patchCatalog 优先更新目标页。成功选择来自任务输入，不能用本轮改派的展示名替代。
func (s *AgentStore) patchCatalog(
	ctx context.Context,
	out []string,
	catalogID, candidate string,
	patch []string,
) error {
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
		if err := applyPreference(item, out[11]); err != nil {
			return err
		}
		item.Title = cmp.Or(out[8], item.Title, agentFallbackTitle)
		item.UpdatedAt = time.UnixMilli(now).UTC()
		patch[3], err = sonic.MarshalString(item)
		if err != nil {
			return ierr.ErrInternal
		}
	}
	patch[0] = out[5]
	body, err := sonic.MarshalString(page)
	if err != nil {
		return ierr.ErrInternal
	}
	patch[2], patch[4] = body, strconv.Itoa(page.Part)
	if len(body)+len(h.CatalogID) > constant.AgentMaxPageBytes {
		if patch[3] == "" {
			return ierr.ErrBadRequest
		}
		// 让扩容的行先从本页移出，不改变其他行的相对顺序。
		item := page.Sessions[index]
		page.Sessions = append(slices.Delete(page.Sessions, index, index+1), item)
		pages, err := s.catalogPages(ctx, out[5], h.Parts)
		if err != nil {
			return err
		}
		pages[page.Part] = page
		size, err := s.storeCatalog(ctx, candidate, pages, &h)
		if err != nil {
			return err
		}
		// 空页码表示已准备好独立候选，Lua 同时校验原版本与候选字段数。
		patch[2], patch[3], patch[4] = strconv.Itoa(size), "", ""
	}
	patch[1], err = sonic.MarshalString(h)
	if err != nil {
		return ierr.ErrInternal
	}
	return nil
}
