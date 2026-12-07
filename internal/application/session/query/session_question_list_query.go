package query

import (
	"context"

	"github.com/samber/lo"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/domain/session"
)

type listSessionQuestionsHandler struct {
	readRepo  session.SessionReadRepository
	metaQuery sessionport.GetSessionMetaByUserHandler
}

// NewListSessionQuestionsHandler 复用会话详情的归属和 demo 白名单校验。
func NewListSessionQuestionsHandler(
	readRepo session.SessionReadRepository,
	metaQuery sessionport.GetSessionMetaByUserHandler,
) sessionport.ListSessionQuestionsHandler {
	return &listSessionQuestionsHandler{readRepo: readRepo, metaQuery: metaQuery}
}

func (h *listSessionQuestionsHandler) Handle(
	ctx context.Context,
	q sessionport.GetSessionMetaByUserQuery,
) ([]sessionport.SessionQuestionView, error) {
	meta, err := h.metaQuery.Handle(ctx, q)
	if err != nil {
		return nil, err
	}
	if len(meta.QuestionIDs) == 0 {
		return []sessionport.SessionQuestionView{}, nil
	}

	questionIDs := lo.SliceToMap(meta.QuestionIDs, func(id uint) (uint, struct{}) { return id, struct{}{} })
	var ids []uint
	for _, id := range meta.MessageIDs {
		if _, ok := questionIDs[id]; ok {
			ids = append(ids, id)
			delete(questionIDs, id)
		}
	}
	rows, err := h.readRepo.FindQuestionPreviews(ctx, ids)
	if err != nil {
		return nil, err
	}
	previews := lo.SliceToMap(rows, func(row session.QuestionPreviewProjection) (uint, string) {
		return row.ID, row.Preview
	})
	return lo.FilterMap(meta.MessageIDs, func(id uint, position int) (sessionport.SessionQuestionView, bool) {
		preview, ok := previews[id]
		return sessionport.SessionQuestionView{MessageID: id, MessageIndex: position, Preview: preview}, ok
	}), nil
}
