package query

import (
	"context"
	"maps"
	"slices"

	"github.com/samber/lo"
	"go.uber.org/zap"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/logger"
)

func detailPageIDs(ids []uint, page, pageSize int) (pageIDs []uint, start int) {
	// 先判断页码是否越界，避免极大页码在计算偏移量时溢出。
	invalid := page < 1 || pageSize < 1
	if invalid || page-1 > len(ids)/pageSize {
		return nil, 0
	}
	start = (page - 1) * pageSize
	pageIDs = ids[start:]
	return pageIDs[:min(pageSize, len(pageIDs))], start
}

// 同一 ID 可能在页内出现多次。仅去重回源请求，调用方仍按原始位置生成视图。
func loadDetailRecords[T sessionport.MessageCacheRecord | sessionport.ToolCacheRecord](
	ctx context.Context,
	ids []uint,
	get func(context.Context, []uint) (map[uint]*T, []uint, error),
	fetch func(context.Context, []uint) (map[uint]*T, error),
	set func(context.Context, []*T) error,
) (map[uint]*T, error) {
	hits, missing, err := get(ctx, ids)
	if err != nil {
		logger.WithCtx(ctx).Warn("[SessionQuery] Read detail cache failed, fallback to DB",
			zap.Error(err), zap.Int("idsLen", len(ids)))
		hits, missing = nil, ids
	}
	if len(missing) == 0 {
		return hits, nil
	}

	fetched, err := fetch(ctx, lo.Uniq(missing))
	if err != nil {
		return nil, err
	}
	if err := set(ctx, slices.Collect(maps.Values(fetched))); err != nil {
		logger.WithCtx(ctx).Warn("[SessionQuery] Write detail cache failed", zap.Error(err))
	}
	return lo.Assign(hits, fetched), nil
}
