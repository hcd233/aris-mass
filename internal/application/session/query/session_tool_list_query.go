package query

import (
	"context"
	"strings"

	"github.com/samber/lo"
	"go.uber.org/zap"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/session"
	"github.com/hcd233/aris-mass/internal/logger"
)

type listSessionToolsHandler struct {
	readRepo  session.SessionReadRepository
	metaQuery sessionport.GetSessionMetaByUserHandler
	cache     sessionport.SessionDetailCache
}

// NewListSessionToolsHandler 构造
func NewListSessionToolsHandler(readRepo session.SessionReadRepository, metaQuery sessionport.GetSessionMetaByUserHandler, detailCache sessionport.SessionDetailCache) sessionport.ListSessionToolsHandler {
	return &listSessionToolsHandler{
		readRepo:  readRepo,
		metaQuery: metaQuery,
		cache:     detailCache,
	}
}

// Handle 处理 tools 分页查询
func (h *listSessionToolsHandler) Handle(ctx context.Context, q sessionport.ListSessionToolsQuery) (*sessionport.ListSessionToolsResult, error) {
	meta, err := h.metaQuery.Handle(ctx, sessionport.GetSessionMetaByUserQuery{
		UserID:            q.UserID,
		IsAdmin:           q.IsAdmin,
		SessionID:         q.SessionID,
		IsDemo:            q.IsDemo,
		AllowedSessionIDs: q.AllowedSessionIDs,
	})
	if err != nil {
		return nil, err
	}

	total := int64(len(meta.ToolIDs))
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" && total > 0 {
		return h.searchByName(ctx, meta.ToolIDs, keyword, q.Page, q.PageSize)
	}

	pageIDs, _ := detailPageIDs(meta.ToolIDs, q.Page, q.PageSize)
	if len(pageIDs) == 0 {
		return &sessionport.ListSessionToolsResult{Tools: []*sessionport.ToolView{}, Total: total}, nil
	}

	hits, err := loadDetailRecords(
		ctx,
		pageIDs,
		h.cache.GetTools,
		h.fetchTools,
		h.cache.SetTools,
	)
	if err != nil {
		return nil, err
	}

	views := lo.FilterMap(pageIDs, func(id uint, _ int) (*sessionport.ToolView, bool) {
		rec, ok := hits[id]
		if !ok {
			return nil, false
		}
		return &sessionport.ToolView{
			ID:        rec.ID,
			Tool:      rec.Tool,
			CreatedAt: rec.CreatedAt,
		}, true
	})
	return &sessionport.ListSessionToolsResult{Tools: views, Total: total}, nil
}

func (h *listSessionToolsHandler) fetchTools(
	ctx context.Context,
	ids []uint,
) (map[uint]*sessionport.ToolCacheRecord, error) {
	records, err := h.readRepo.FindToolsByIDs(ctx, ids)
	if err != nil {
		logger.WithCtx(ctx).Error("[SessionQuery] FindToolsByIDs failed", zap.Error(err))
		return nil, ierr.Wrap(ierr.ErrDBQuery, err, "find tools by ids")
	}
	return lo.SliceToMap(records, func(row *session.ToolDetailProjection) (uint, *sessionport.ToolCacheRecord) {
		return row.ID, (*sessionport.ToolCacheRecord)(row)
	}), nil
}

// searchByName 按工具名搜索：过滤与分页都在数据库完成，不经工具缓存
func (h *listSessionToolsHandler) searchByName(ctx context.Context, toolIDs []uint, keyword string, page, pageSize int) (*sessionport.ListSessionToolsResult, error) {
	records, total, err := h.readRepo.SearchToolsByName(ctx, toolIDs, keyword, page, pageSize)
	if err != nil {
		logger.WithCtx(ctx).Error("[SessionQuery] SearchToolsByName failed", zap.Error(err))
		return nil, ierr.Wrap(ierr.ErrDBQuery, err, "search tools by name")
	}
	views := lo.Map(records, func(t *session.ToolDetailProjection, _ int) *sessionport.ToolView {
		return &sessionport.ToolView{ID: t.ID, Tool: t.Tool, CreatedAt: t.CreatedAt}
	})
	return &sessionport.ListSessionToolsResult{Tools: views, Total: total}, nil
}
