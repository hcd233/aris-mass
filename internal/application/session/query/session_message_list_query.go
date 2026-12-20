package query

import (
	"context"

	"github.com/samber/lo"
	"go.uber.org/zap"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/session"
	"github.com/hcd233/aris-mass/internal/logger"
)

type listSessionMessagesHandler struct {
	readRepo  session.SessionReadRepository
	metaQuery sessionport.GetSessionMetaByUserHandler
	cache     sessionport.SessionDetailCache
}

// NewListSessionMessagesHandler 构造
func NewListSessionMessagesHandler(readRepo session.SessionReadRepository, metaQuery sessionport.GetSessionMetaByUserHandler, detailCache sessionport.SessionDetailCache) sessionport.ListSessionMessagesHandler {
	return &listSessionMessagesHandler{
		readRepo:  readRepo,
		metaQuery: metaQuery,
		cache:     detailCache,
	}
}

// Handle 复用 metaQuery 完成"权限校验+元数据获取"，再在内存中切片+缓存批读
func (h *listSessionMessagesHandler) Handle(ctx context.Context, q sessionport.ListSessionMessagesQuery) (*sessionport.ListSessionMessagesResult, error) {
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

	total := int64(len(meta.MessageIDs))
	pageIDs, start := detailPageIDs(meta.MessageIDs, q.Page, q.PageSize)
	if len(pageIDs) == 0 {
		return &sessionport.ListSessionMessagesResult{Messages: []*sessionport.MessageView{}, Total: total}, nil
	}

	hits, err := loadDetailRecords(
		ctx,
		pageIDs,
		h.cache.GetMessages,
		h.fetchMessages,
		h.cache.SetMessages,
	)
	if err != nil {
		return nil, err
	}

	views := lo.FilterMap(pageIDs, func(id uint, i int) (*sessionport.MessageView, bool) {
		rec, ok := hits[id]
		if !ok {
			return nil, false
		}
		position := start + i
		return &sessionport.MessageView{
			ID:           rec.ID,
			ModelID:      rec.ModelID,
			Message:      rec.Message,
			CreatedAt:    rec.CreatedAt,
			MessageIndex: &position,
		}, true
	})
	return &sessionport.ListSessionMessagesResult{Messages: views, Total: total}, nil
}

func (h *listSessionMessagesHandler) fetchMessages(
	ctx context.Context,
	ids []uint,
) (map[uint]*sessionport.MessageCacheRecord, error) {
	records, err := h.readRepo.FindMessagesByIDs(ctx, ids)
	if err != nil {
		logger.WithCtx(ctx).Error("[SessionQuery] FindMessagesByIDs failed", zap.Error(err))
		return nil, ierr.Wrap(ierr.ErrDBQuery, err, "find messages by ids")
	}
	return lo.SliceToMap(records, func(row *session.MessageDetailProjection) (uint, *sessionport.MessageCacheRecord) {
		return row.ID, (*sessionport.MessageCacheRecord)(row)
	}), nil
}
