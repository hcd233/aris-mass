package agent

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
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
			for {
				err := c.refresh(ctx, tool, tick)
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
				case <-tool.wake:
				}
			}
		})
	}
	return group.Wait()
}

func (c *Catalog) refresh(parent context.Context, tool *toolCatalog, tick <-chan time.Time) error {
	c.mu.Lock()
	if parent.Err() != nil || tool.waitPoll != 0 {
		c.mu.Unlock()
		return parent.Err()
	}
	writing := make(map[string]bool, len(tool.active))
	for id, task := range tool.active {
		if task.action == enum.AgentActionCreate && id == task.id {
			tool.pending = true
			c.mu.Unlock()
			return nil
		}
		if task.action != enum.AgentActionHistory {
			writing[id] = true
		}
	}
	tool.pending = false
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	tool.cancel = cancel
	tool.generation++
	name := tool.summary.Harness
	header := wire.ReportInput{
		BootID: c.input.BootID, Harness: name, Generation: tool.generation, BaseRevision: tool.revision,
		Parts: 1, Capabilities: []string{}, Workspaces: []wire.Workspace{}, Sessions: []wire.Session{},
	}
	c.mu.Unlock()

	idx, pages, skipped := c.scan(ctx, header, writing)
	c.mu.Lock()
	if ctx.Err() == nil {
		tool.skipped = skipped
		if idx == nil {
			// 工具不可用立即撤销本机执行能力，无需等待网络确认。
			tool.summary.Status = pages[0].Status
			tool.summary.Capabilities = []string{}
			tool.models = nil
		} else if len(idx.models) == 0 && (tool.models != nil || idx.models != nil) {
			// 枚举被撤销或已无可用模型时，网络确认前也不能继续使用旧表。
			tool.models = map[string]native.Model{}
			tool.published = 0
		}
	}
	c.mu.Unlock()
	err := c.publish(
		ctx,
		pages,
		tick,
		tool.wake,
	)

	c.mu.Lock()
	defer c.mu.Unlock()
	tool.cancel = nil
	if ctx.Err() != nil {
		// 写入取消的是本轮清单，不能吞掉同时返回的认证失败。
		return err
	}
	if errors.Is(err, ierr.ErrResourceLocked) {
		tool.waitPoll = c.poll + 1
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
	tool.published = header.Generation
	tool.targets = idx.targets
	tool.models = idx.models
	tool.summary = wire.Harness{
		Harness: name, Status: enum.AgentStatusReady, Version: idx.report.Version,
		Capabilities: idx.report.Capabilities, Parts: len(pages),
		WorkspaceCount: len(idx.report.Workspaces), SessionCount: len(idx.report.Sessions),
	}
	return nil
}

func (c *Catalog) scan(ctx context.Context, header wire.ReportInput, writing map[string]bool) (*localIndex, []wire.ReportInput, int) {
	adapter := c.input.Discover(header.Harness)
	if adapter == nil {
		header.Status = enum.AgentStatusMissing
		return nil, []wire.ReportInput{header}, 0
	}
	cwd, start := c.startDir()
	snapshot, err := adapter.Scan(ctx, cwd)
	if err == nil && snapshot.Status == enum.AgentStatusMissing {
		header.Status = enum.AgentStatusMissing
		return nil, []wire.ReportInput{header}, 0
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
		if pages := splitCatalog(idx.report); len(pages) > 0 {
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
	wake <-chan struct{},
) error {
	delay := time.Second
	for i := 0; i < len(pages); {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := c.input.Report(ctx, pages[i])
		if api.IsAgentRetryable(err) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick:
				return err
			case <-wake:
				return err
			case <-time.After(delay - rand.N(delay/retryJitterFactor)): //nolint:gosec // 仅用于网络退避抖动
				delay = min(delay*2, retryCeiling)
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
func splitCatalog(in wire.ReportInput) []wire.ReportInput {
	dirs := len(in.Workspaces)
	sessions := dirs + len(in.Sessions)
	count := sessions + len(in.Models)
	sessionIndex := func(i int) int { return min(max(0, i-dirs), len(in.Sessions)) }
	page := func(start, end int) wire.ReportInput {
		p := in
		p.Workspaces = in.Workspaces[min(start, dirs):min(end, dirs)]
		p.Sessions = in.Sessions[sessionIndex(start):sessionIndex(end)]
		p.Models = in.Models[max(0, start-sessions):max(0, end-sessions)]
		return p
	}
	header := page(0, 0)
	header.Part, header.Parts = constant.AgentMaxParts-1, constant.AgentMaxParts
	raw, err := sonic.Marshal(header)
	if err != nil || len(raw) > constant.AgentMaxPageBytes {
		return nil
	}
	overhead := len(raw)
	if len(in.Models) != 0 {
		// models 在空页头中因 omitempty 缺席。
		overhead += len(`,"models":[]`)
	}
	pages := []wire.ReportInput{}
	start, size := 0, overhead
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
	total := 0
	for i := range pages {
		pages[i].Part, pages[i].Parts = i, len(pages)
		encoded, err := sonic.Marshal(pages[i])
		total += len(encoded)
		if err != nil || len(encoded) > constant.AgentMaxPageBytes || total > constant.AgentMaxCatalogBytes {
			return nil
		}
	}
	return pages
}
