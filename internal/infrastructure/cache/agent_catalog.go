package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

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
	if slices.ContainsFunc(in.Sessions, func(item wire.Session) bool { return item.NativeEffort }) {
		return result, ierr.ErrBadRequest
	}
	raw, err := sonic.Marshal(in)
	if err != nil || len(raw) > constant.AgentMaxPageBytes {
		return result, ierr.ErrBadRequest
	}
	digest := sha256.Sum256(raw)
	prefix := agentPrefix(a.UserID)
	stage := fmt.Sprintf(constant.AgentStageKeyTemplate, prefix, a.MachineID, in.Harness)
	keys := deviceKeys(a, stage)
	args := []string{agentStage, a.MachineID, in.BootID, strconv.FormatUint(uint64(a.APIKeyID), agentDecimal), in.Harness,
		strconv.FormatInt(in.BaseRevision, 10), strconv.FormatInt(in.Generation, 10),
		strconv.Itoa(in.Part), strconv.Itoa(in.Parts), hex.EncodeToString(digest[:])}
	meta := in
	// 暂存头与旧副本保持一致，同一代次可以跨版本继续上报。
	meta.Part, meta.Sessions, meta.Workspaces, meta.Models = 0, nil, nil, nil
	header, err := sonic.MarshalString(meta)
	if err != nil {
		return result, ierr.ErrBadRequest
	}
	page := wire.CatalogPage{
		Part: in.Part, Parts: in.Parts, Workspaces: in.Workspaces, Sessions: in.Sessions,
		ModelSelection: in.ModelSelection, Models: in.Models,
	}
	requiresV2 := in.ModelSelection || in.Models != nil || slices.ContainsFunc(in.Sessions, func(item wire.Session) bool {
		return item.ModelKey != "" || item.FollowNative
	})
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
	stageArgs := args
	stageArgs = append(stageArgs, header, body, strconv.Itoa(len(raw)), strconv.Itoa(constant.AgentMaxCatalogBytes),
		string(content[:]), strconv.FormatBool(requiresV2))
	out, err := s.agentRun(ctx, catalogScript, keys, stageArgs)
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
		size, err = s.buildCatalog(ctx, stage, candidate, out[2], &h)
		if errors.Is(err, ierr.ErrResourceLocked) {
			return s.confirmCatalog(ctx, keys, stageArgs, result)
		}
		if err != nil {
			return wire.ReportResult{}, err
		}
		keys = deviceKeys(a, stage, candidate)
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

// 并发末页可能已发布并清理暂存。用原代次和摘要确认该次提交，不能覆盖胜者。
func (s *AgentStore) confirmCatalog(ctx context.Context, keys, stageArgs []string, result wire.ReportResult) (wire.ReportResult, error) {
	out, err := s.agentRun(ctx, catalogScript, keys, stageArgs)
	if err != nil {
		return wire.ReportResult{}, err
	}
	if out[0] != agentCommitted {
		return wire.ReportResult{}, ierr.ErrResourceLocked
	}
	result.Committed = true
	return result, nil
}

// buildCatalog 每次发布使用独立候选键。并发重试失败或进程崩溃时由暂存 TTL 回收。
func (s *AgentStore) buildCatalog(
	ctx context.Context,
	stage, candidate, machine string,
	h *wire.Harness,
) (int, error) {
	pages, err := s.catalogPages(ctx, stage, h.Parts)
	if err != nil {
		return 0, err
	}
	if err := s.mergePreferences(ctx, machine, h.Harness, pages); err != nil {
		return 0, err
	}
	return s.storeCatalog(ctx, candidate, pages, h)
}

func (s *AgentStore) catalogPages(ctx context.Context, key string, parts int) ([]wire.CatalogPage, error) {
	fields := make([]string, parts)
	for i := range fields {
		fields[i] = "page:" + strconv.Itoa(i)
	}
	raw, err := s.client.HMGet(ctx, key, fields...).Result()
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, "read catalog pages")
	}
	pages := make([]wire.CatalogPage, parts)
	for i, v := range raw {
		body, ok := v.(string)
		if !ok || sonic.UnmarshalString(body, &pages[i]) != nil || pages[i].Part != i || pages[i].Parts != parts {
			return nil, ierr.ErrResourceLocked
		}
		for j := range pages[i].Sessions {
			item := &pages[i].Sessions[j]
			item.UpdatedAt = item.UpdatedAt.UTC()
		}
	}
	return pages, nil
}

func (s *AgentStore) storeCatalog(
	ctx context.Context,
	candidate string,
	pages []wire.CatalogPage,
	h *wire.Harness,
) (int, error) {
	dirs, sessions, err := command.CatalogMembers(pages)
	if err != nil {
		return 0, err
	}
	index := map[string]string{}
	var models int
	for _, page := range pages {
		for _, model := range page.Models {
			// 档位标识不允许冒号，边界分隔避免 low 误匹配 verylow。
			index["model:"+model.Key] = ":" + strings.Join(model.Efforts, ":") + ":"
			models++
		}
	}
	if err := indexCatalogPages(pages, h, index); err != nil {
		return 0, err
	}
	if pages[0].ModelSelection {
		index["models"] = strconv.Itoa(models)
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

// 偏好随设备续期，单次重扫缺少的会话不入新清单，也不清除其选择。
func (s *AgentStore) mergePreferences(ctx context.Context, machine, harness string, pages []wire.CatalogPage) error {
	if machine == "" {
		return nil
	}
	keys := []string{}
	items := []*wire.Session{}
	for _, page := range pages {
		for i := range page.Sessions {
			item := &page.Sessions[i]
			keys = append(keys, harness+":web:"+item.WorkspaceID+":"+item.SessionID)
			items = append(items, item)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	values, err := s.client.HMGet(ctx, machine, keys...).Result()
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "read catalog preferences")
	}
	for i, value := range values {
		if pref, ok := value.(string); ok {
			if err := applyPreference(items[i], pref); err != nil {
				return err
			}
		}
	}
	return nil
}

// 只有成功的 Web 选择才生成覆盖项。原生会话时间也会因改派或改名变化，不能证明用户改选。
func applyPreference(item *wire.Session, raw string) error {
	if raw == "" {
		return nil
	}
	var pref wire.Session
	if sonic.UnmarshalString(raw, &pref) != nil {
		return ierr.ErrInternal
	}
	item.ModelKey, item.Effort, item.FollowNative = pref.ModelKey, pref.Effort, pref.FollowNative
	// 旧版偏好也只在显式 Web 选择成功后写入；不能从 CLI 会话缺少档位推断。
	item.NativeEffort = pref.ModelKey != "" && pref.Effort == ""
	return nil
}
