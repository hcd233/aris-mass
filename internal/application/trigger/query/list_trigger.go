package query

import (
	"context"

	"github.com/samber/lo"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/trigger/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/trigger"
	"github.com/hcd233/aris-mass/internal/domain/trigger/aggregate"
	"github.com/hcd233/aris-mass/internal/logger"
)

var validSortFields = map[string]bool{
	constant.FieldID:        true,
	constant.FieldWord:      true,
	constant.FieldAction:    true,
	constant.FieldHitCount:  true,
	constant.FieldCreatedAt: true,
}

type listTriggerHandler struct {
	repo trigger.TriggerRepository
}

func NewListTriggerHandler(repo trigger.TriggerRepository) port.ListTriggerHandler {
	return &listTriggerHandler{repo: repo}
}

func (h *listTriggerHandler) Handle(ctx context.Context, q port.ListTriggerQuery) ([]*port.TriggerView, *model.PageInfo, error) {
	if q.SortField != "" && !validSortFields[q.SortField] {
		logger.WithCtx(ctx).Warn("[TriggerQuery] Invalid sort field", zap.String("sortField", q.SortField))
		return nil, nil, ierr.New(ierr.ErrValidation, "invalid sort field: "+q.SortField)
	}

	items, pageInfo, err := h.repo.Paginate(ctx, q.CommonParam)
	if err != nil {
		return nil, nil, err
	}
	views := lo.Map(items, func(b *aggregate.Trigger, _ int) *port.TriggerView {
		return &port.TriggerView{
			ID:        b.AggregateID(),
			Word:      b.Word(),
			Action:    b.Action(),
			HitCount:  b.HitCount(),
			CreatedAt: b.CreatedAt(),
		}
	})
	return views, pageInfo, nil
}
