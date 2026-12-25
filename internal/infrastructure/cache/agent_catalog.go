package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/command"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

func (s *AgentStore) Report(ctx context.Context, a port.Actor, in wire.ReportInput) (wire.ReportResult, error) {
	var result wire.ReportResult
	if err := command.ValidateReport(a, in); err != nil {
		return result, err
	}
	raw, err := sonic.Marshal(in)
	if err != nil || len(raw) > constant.AgentMaxPageBytes {
		return result, ierr.ErrBadRequest
	}
	digest := sha256.Sum256(raw)
	prefix := agentPrefix(a.UserID)
	stage := fmt.Sprintf(constant.AgentStageKeyTemplate, prefix, a.MachineID, in.Harness)
	keys := append(machineKeys(prefix, a.MachineID), stage)
	args := []string{agentStage, a.MachineID, in.BootID, strconv.FormatUint(uint64(a.APIKeyID), agentDecimal), in.Harness,
		strconv.FormatInt(in.BaseRevision, 10), strconv.FormatInt(in.Generation, 10),
		strconv.Itoa(in.Part), strconv.Itoa(in.Parts), hex.EncodeToString(digest[:])}
	meta := in
	// 暂存头与旧副本保持一致，同一代次可以跨版本继续上报。
	meta.Part, meta.Sessions, meta.Workspaces = 0, nil, nil
	header, err := sonic.MarshalString(meta)
	if err != nil {
		return result, ierr.ErrBadRequest
	}
	page := wire.CatalogPage{Part: in.Part, Parts: in.Parts, Workspaces: in.Workspaces, Sessions: in.Sessions}
	body, err := sonic.MarshalString(page)
	if err != nil {
		return result, ierr.ErrBadRequest
	}
	// 代次用于防重放，不是可见内容。首段包含全局元信息，其余段已校验暂存头。
	stable := ""
	if in.Part == 0 {
		meta.Generation = 0
		stable, err = sonic.MarshalString(meta)
		if err != nil {
			return result, ierr.ErrBadRequest
		}
	}
	content := sha256.Sum256([]byte(stable + body))
	out, err := s.agentRun(
		ctx,
		catalogScript,
		keys,
		append(args, header, body, strconv.Itoa(len(raw)), strconv.Itoa(constant.AgentMaxCatalogBytes), string(content[:])),
	)
	if err != nil {
		return result, err
	}
	result = wire.ReportResult{Generation: in.Generation, NextPart: in.Parts, Committed: out[0] == agentCommitted}
	if result.Committed {
		return result, nil
	}
	result.NextPart, err = strconv.Atoi(out[1])
	if err != nil {
		return wire.ReportResult{}, ierr.ErrInternal
	}
	if in.Part+1 != in.Parts {
		return result, nil
	}

	h := wire.Harness{Harness: in.Harness, Version: in.Version, Capabilities: in.Capabilities, Status: in.Status}
	size := 0
	if in.Status == enum.AgentStatusReady {
		h.CatalogID = uuid.NewString()
		h.Parts = in.Parts
		candidate := fmt.Sprintf(constant.AgentCatalogKeyTemplate, prefix, a.MachineID, in.Harness, h.CatalogID)
		keys = append(keys, candidate)
		size, err = s.buildCatalog(ctx, stage, candidate, &h)
		if err != nil {
			return wire.ReportResult{}, err
		}
	}
	summary, err := sonic.MarshalString(h)
	if err != nil {
		return wire.ReportResult{}, ierr.ErrInternal
	}
	args[0] = agentPublish
	if _, err = s.agentRun(ctx, catalogScript, keys, append(args, in.Status, summary, strconv.Itoa(size))); err != nil {
		return wire.ReportResult{}, err
	}
	result.Committed = true
	return result, nil
}

// buildCatalog 每次发布使用独立候选键。并发重试失败或进程崩溃时由暂存 TTL 回收。
func (s *AgentStore) buildCatalog(ctx context.Context, stage, candidate string, h *wire.Harness) (int, error) {
	fields := make([]string, h.Parts)
	for i := range fields {
		fields[i] = "page:" + strconv.Itoa(i)
	}
	raw, err := s.client.HMGet(ctx, stage, fields...).Result()
	if err != nil {
		return 0, ierr.Wrap(ierr.ErrInternal, err, "read staged catalog")
	}
	pages := make([]wire.CatalogPage, h.Parts)
	index := map[string]string{}
	for i, v := range raw {
		body, ok := v.(string)
		if !ok || sonic.UnmarshalString(body, &pages[i]) != nil || pages[i].Part != i || pages[i].Parts != h.Parts {
			return 0, ierr.ErrResourceLocked
		}
		index[fields[i]] = body
		for _, session := range pages[i].Sessions {
			index["part:"+session.SessionID] = strconv.Itoa(i)
		}
	}
	dirs, sessions, err := command.CatalogMembers(pages)
	if err != nil {
		return 0, err
	}
	h.WorkspaceCount, h.SessionCount = len(dirs), len(sessions)
	for id, w := range dirs {
		index["workspace:"+id] = strconv.FormatBool(w.Available)
	}
	for id, session := range sessions {
		data, err := sonic.MarshalString(session)
		if err != nil {
			return 0, ierr.ErrInternal
		}
		index["session:"+id] = data
	}
	pipe := s.client.TxPipeline()
	pipe.HSet(ctx, candidate, index)
	pipe.Expire(ctx, candidate, constant.AgentStageTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, ierr.Wrap(ierr.ErrInternal, err, "write candidate catalog")
	}
	return len(index), nil
}
