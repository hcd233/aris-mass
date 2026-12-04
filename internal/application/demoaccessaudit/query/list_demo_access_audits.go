package query

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/demoaccessaudit/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/logger"
)

var validSortFields = map[string]bool{
	constant.FieldID:        true,
	constant.FieldAction:    true,
	constant.FieldPath:      true,
	constant.FieldIP:        true,
	constant.FieldCreatedAt: true,
}

type listDemoAccessAuditsHandler struct {
	repo port.DemoAccessAuditRepository
}

// NewListDemoAccessAuditsHandler 构造列出 Demo 访问审计处理器
func NewListDemoAccessAuditsHandler(repo port.DemoAccessAuditRepository) port.ListDemoAccessAuditsHandler {
	return &listDemoAccessAuditsHandler{repo: repo}
}

// Handle 处理列出 Demo 访问审计请求
func (h *listDemoAccessAuditsHandler) Handle(ctx context.Context, param model.CommonParam, startTime, endTime time.Time, filterStr string) ([]*port.DemoAccessAuditView, *model.PageInfo, error) {
	if param.SortField != "" && !validSortFields[param.SortField] {
		logger.WithCtx(ctx).Warn("[DemoAuditQuery] Invalid sort field", zap.String("sortField", param.SortField))
		return nil, nil, ierr.New(ierr.ErrValidation, "invalid sort field: "+param.SortField)
	}
	param.QueryFields = []string{constant.FieldPath, constant.FieldIP}
	return h.repo.List(ctx, param, startTime, endTime, filterStr)
}
