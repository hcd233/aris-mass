package query

import (
	"context"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/cronmgmt/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/logger"
)

var validSortFields = map[string]bool{
	constant.FieldName:      true,
	constant.FieldSpec:      true,
	constant.FieldEnabled:   true,
	constant.FieldCreatedAt: true,
	constant.FieldUpdatedAt: true,
}

// listCronJobsHandler 列出 CronJob 处理器
type listCronJobsHandler struct{ repo port.CronJobRepository }

// NewListCronJobsHandler 构造列出 CronJob 处理器
func NewListCronJobsHandler(repo port.CronJobRepository) port.ListCronJobsHandler {
	return &listCronJobsHandler{repo: repo}
}

// Handle 处理列出 CronJob 请求
func (h *listCronJobsHandler) Handle(ctx context.Context, param model.CommonParam) ([]*port.CronJobView, *model.PageInfo, error) {
	if param.SortField != "" && !validSortFields[param.SortField] {
		logger.WithCtx(ctx).Warn("[CronQuery] Invalid sort field", zap.String("sortField", param.SortField))
		return nil, nil, ierr.New(ierr.ErrValidation, "invalid sort field: "+param.SortField)
	}
	if param.SortField == "" {
		param.SortField = constant.FieldName
	}
	param.QueryFields = []string{constant.FieldName, constant.FieldSpec}
	return h.repo.List(ctx, param)
}
