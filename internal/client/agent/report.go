package agent

import (
	"context"
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/agent/pi"
	"github.com/hcd233/aris-mass/internal/client/api"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"golang.org/x/sync/errgroup"
)

// Run 为每个工具分别串行扫描和发布。鉴权失败时通知调度器停止本批次。
func (c *Catalog) Run(ctx context.Context) error {
	group, ctx := errgroup.WithContext(ctx)
	for _, tool := range c.tools {
		group.Go(func() error {
			tick := time.Tick(time.Minute)
			var periodic bool
			for {
				err := c.refresh(ctx, tool, tick, periodic)
				periodic = false
				if errors.Is(err, ierr.ErrUnauthorized) || errors.Is(err, ierr.ErrNoPermission) {
					return err
				}
				// 重试期间已收到重扫信号，立即开始新代次。
				if api.IsAgentRetryable(err) {
					continue
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-tick:
					periodic = true
				case <-tool.wake:
				}
			}
		})
	}
	return group.Wait()
}

func (c *Catalog) refresh(parent context.Context, tool *toolCatalog, tick <-chan time.Time, periodic bool) error {
	c.mu.Lock()
	if parent.Err() != nil || tool.waitPoll != noPendingPoll {
		// 首次扫描前的等待只可能来自注册版本表缺项或非法，写后等新版本本身不是故障。
		if parent.Err() == nil && tool.generation == initialGeneration {
			c.updateSync(tool, ierr.ErrProxyResponse)
		}
		c.mu.Unlock()
		return parent.Err()
	}
	writing := make(map[string]native.Target, len(tool.active))
	for id, task := range tool.active {
		if task.action == enum.AgentActionCreate {
			if id == task.id {
				tool.pending = true
				c.mu.Unlock()
				return nil
			}
			writing[id] = native.Target{File: task.file}
		} else if task.action != enum.AgentActionHistory {
			writing[id] = tool.targets[id]
		}
	}
	tool.pending = false
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	tool.cancel = cancel
	tool.generation++
	// 先作废确认。发布失败、回执不确定或写入撤销本轮后，下次必须重传。
	previous := tool.confirmed
	tool.confirmed = emptyField
	name := tool.summary.Harness
	header := wire.ReportInput{
		BootID: c.input.BootID, Harness: name, Generation: tool.generation, BaseRevision: tool.revision,
		Parts: singlePart, Capabilities: []string{}, Workspaces: []wire.Workspace{}, Sessions: []wire.Session{},
	}
	c.mu.Unlock()

	idx, pages, skipped := c.scan(ctx, header, writing)
	c.mu.Lock()
	if ctx.Err() == nil {
		tool.skipped = skipped
		c.revokeUnavailable(tool, idx, pages[firstPart].Status)
	}
	c.mu.Unlock()
	var err error
	if !periodic || idx == nil || idx.digest != previous {
		err = c.publish(
			ctx,
			pages,
			tick,
			tool,
		)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	tool.cancel = nil
	if ctx.Err() != nil {
		// 写入取消的是本轮清单，不能吞掉同时返回的认证失败。
		return err
	}
	c.updateSync(tool, err)
	if errors.Is(err, ierr.ErrResourceLocked) {
		tool.waitPoll = c.poll + pollStep
		return err
	}
	if err != nil || idx == nil {
		return err
	}
	// 写入开始和结束均会取消在途扫描。仍在写入时只保留原句柄及适配器核验过的回写。
	for id := range writing {
		if target, ok := tool.targets[id]; ok {
			idx.targets[id] = target
		} else {
			delete(idx.targets, id)
		}
	}
	tool.confirmed = idx.digest
	tool.published = header.Generation
	tool.targets = idx.targets
	tool.models = idx.models
	c.updateSummary(tool, wire.Harness{
		Harness: name, Status: enum.AgentStatusReady, Version: idx.report.Version,
		Capabilities: idx.report.Capabilities, Parts: len(pages),
		WorkspaceCount: len(idx.report.Workspaces), SessionCount: len(idx.report.Sessions),
	})
	return nil
}

// 以下状态转换均在 c.mu 内发生。就绪要等完整清单发布，停用则立即生效。
func (c *Catalog) revokeUnavailable(tool *toolCatalog, idx *localIndex, status string) {
	if idx == nil {
		// 工具不可用立即撤销本机执行能力，无需等待网络确认。
		summary := tool.summary
		summary.Status = status
		summary.Capabilities = []string{}
		c.updateSummary(tool, summary)
		tool.models = nil
	} else if len(idx.models) == emptyList && (tool.models != nil || idx.models != nil) {
		// 枚举被撤销或已无可用模型时，网络确认前也不能继续使用旧表。
		tool.models = map[string]native.Model{}
		tool.published = initialGeneration
	}
}

func (c *Catalog) updateSummary(tool *toolCatalog, summary wire.Harness) {
	previous := tool.summary.Status
	tool.summary = summary
	if previous == summary.Status {
		return
	}
	entry := LogEntry{Level: enum.AgentLogWarn, Tool: summary.Harness}
	switch summary.Status {
	case enum.AgentStatusMissing:
		entry.Event = enum.AgentLogToolMissing
	case enum.AgentStatusDegraded:
		entry.Event, entry.Skipped = enum.AgentLogToolDegraded, tool.skipped
	case enum.AgentStatusReady:
		entry.Level, entry.Event = enum.AgentLogInfo, enum.AgentLogToolReady
		entry.Workspaces, entry.Sessions, entry.Skipped = summary.WorkspaceCount, summary.SessionCount, tool.skipped
	}
	c.input.Events.Record(entry)
}

func (c *Catalog) updateSync(tool *toolCatalog, err error) {
	failed := err != nil
	if tool.hasSyncFailure == failed {
		return
	}
	tool.hasSyncFailure = failed
	entry := LogEntry{Level: enum.AgentLogInfo, Event: enum.AgentLogSyncRecovered, Tool: tool.summary.Harness}
	if failed {
		entry.Level, entry.Event, entry.Reason = enum.AgentLogWarn, enum.AgentLogSyncFailed, systemReason(err)
		entry.TraceID = api.TraceID(err)
	}
	c.input.Events.Record(entry)
}

type fileScanner interface {
	ScanFiles(context.Context, string, *pi.Index, map[string]native.Target) (native.Snapshot, error)
}

func (c *Catalog) scan(
	ctx context.Context,
	header wire.ReportInput,
	writing map[string]native.Target,
) (*localIndex, []wire.ReportInput, int) {
	adapter := c.input.Discover(header.Harness)
	if adapter == nil {
		header.Status = enum.AgentStatusMissing
		return nil, []wire.ReportInput{header}, noSkipped
	}
	cwd, start := c.startDir()
	var snapshot native.Snapshot
	var err error
	if scanner, ok := adapter.(fileScanner); ok {
		// 每轮都重新发现适配器，文件缓存只随当前工具和启动批次生存。
		snapshot, err = scanner.ScanFiles(
			ctx,
			cwd,
			&c.tools[header.Harness].files,
			writing,
		)
	} else {
		snapshot, err = adapter.Scan(ctx, cwd)
	}
	if err == nil && snapshot.Status == enum.AgentStatusMissing {
		header.Status = enum.AgentStatusMissing
		return nil, []wire.ReportInput{header}, noSkipped
	}
	header.Status = enum.AgentStatusReady
	idx := &localIndex{
		report:  header,
		writing: writing,
		base: native.Target{
			Harness: header.Harness, MachineID: c.input.Registration.MachineID, Adapter: adapter,
			CWD: c.input.CWD, DirInfo: start,
		},
	}
	if err == nil && snapshot.Status == enum.AgentStatusReady && idx.build(ctx, snapshot) {
		if pages := idx.splitCatalog(); len(pages) > emptyList {
			return idx, pages, snapshot.Skipped
		}
	}
	header.Status = enum.AgentStatusDegraded
	return nil, []wire.ReportInput{header}, snapshot.Skipped
}

func (c *Catalog) publish(
	ctx context.Context,
	pages []wire.ReportInput,
	tick <-chan time.Time,
	tool *toolCatalog,
) error {
	delay := time.Second
	for i := firstPart; i < len(pages); {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := c.input.Report(ctx, pages[i])
		if api.IsAgentRetryable(err) {
			// 本页会原地重试，不能等 publish 返回才记录首次失败。
			c.mu.Lock()
			if ctx.Err() == nil {
				c.updateSync(tool, err)
			}
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick:
				return err
			case <-tool.wake:
				return err
			case <-time.After(delay - rand.N(delay/retryJitterFactor)): //nolint:gosec // 仅用于网络退避抖动
				delay = min(delay*retryMultiplier, retryCeiling)
				continue
			}
		}
		if err != nil {
			return err
		}
		delay = time.Second
		if result.Generation != pages[i].Generation || result.NextPart <= i || result.NextPart > len(pages) {
			return ierr.ErrProxyResponse
		}
		if result.Committed != (result.NextPart == len(pages)) {
			return ierr.ErrProxyResponse
		}
		i = result.NextPart
	}
	return nil
}

// 按目录、会话、模型顺序逐条计实际 JSON 长度，避免反复编码持续增长的整页。
func (idx *localIndex) splitCatalog() []wire.ReportInput {
	in := idx.report
	dirs := len(in.Workspaces)
	sessions := dirs + len(in.Sessions)
	count := sessions + len(in.Models)
	sessionIndex := func(i int) int { return min(max(firstItem, i-dirs), len(in.Sessions)) }
	page := func(start, end int) wire.ReportInput {
		p := in
		p.Workspaces = in.Workspaces[min(start, dirs):min(end, dirs)]
		p.Sessions = in.Sessions[sessionIndex(start):sessionIndex(end)]
		p.Models = in.Models[max(firstItem, start-sessions):max(firstItem, end-sessions)]
		return p
	}
	header := page(firstItem, firstItem)
	header.Part, header.Parts = constant.AgentMaxParts-partIndexOffset, constant.AgentMaxParts
	raw, err := sonic.Marshal(header)
	if err != nil || len(raw) > constant.AgentMaxPageBytes {
		return nil
	}
	overhead := len(raw)
	if len(in.Models) != emptyList {
		// models 在空页头中因 omitempty 缺席。
		overhead += modelsFieldBytes
	}
	// 复用逐项编码，摘要覆盖 boot、工具、版本、能力和目录、会话、模型各行，排除递增代次及分页边界。
	header.Generation = initialGeneration
	raw, err = sonic.Marshal(header)
	if err != nil {
		return nil
	}
	digest := sha256.New()
	digest.Write(raw)
	pages := []wire.ReportInput{}
	start, size := firstItem, overhead
	for i := range count {
		switch {
		case i < dirs:
			raw, err = sonic.Marshal(in.Workspaces[i])
		case i < sessions:
			raw, err = sonic.Marshal(in.Sessions[i-dirs])
		default:
			raw, err = sonic.Marshal(in.Models[i-sessions])
		}
		if err != nil || overhead+len(raw) > constant.AgentMaxPageBytes {
			return nil
		}
		digest.Write(raw)
		if i > start && i != dirs && i != sessions {
			size++
		}
		if size+len(raw) > constant.AgentMaxPageBytes {
			pages = append(pages, page(start, i))
			if len(pages) == constant.AgentMaxParts {
				return nil
			}
			start, size = i, overhead
		}
		size += len(raw)
	}
	pages = append(pages, page(start, count))
	var total int
	for i := range pages {
		pages[i].Part, pages[i].Parts = i, len(pages)
		encoded, err := sonic.Marshal(pages[i])
		total += len(encoded)
		if err != nil || len(encoded) > constant.AgentMaxPageBytes || total > constant.AgentMaxCatalogBytes {
			return nil
		}
	}
	idx.digest = string(digest.Sum(nil))
	return pages
}
