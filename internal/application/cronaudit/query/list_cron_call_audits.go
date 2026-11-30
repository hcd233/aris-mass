package query

import (
	"context"
	"time"

	"github.com/hcd233/aris-mass/internal/application/cronaudit/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/model"
)

// listCronCallAuditsHandler 列出 CronCallAudit 处理器
type listCronCallAuditsHandler struct{ repo port.CronCallAuditRepository }

// NewListCronCallAuditsHandler 构造列出 CronCallAudit 处理器
func NewListCronCallAuditsHandler(repo port.CronCallAuditRepository) port.ListCronCallAuditsHandler {
	return &listCronCallAuditsHandler{repo: repo}
}

// Handle 处理列出 CronCallAudit 请求
func (h *listCronCallAuditsHandler) Handle(ctx context.Context, param model.CommonParam, startTime, endTime time.Time, filterStr string) ([]*port.CronCallAuditView, *model.PageInfo, error) {
	param.QueryFields = []string{constant.FieldCronName, constant.FieldTraceID}
	return h.repo.List(ctx, param, startTime, endTime, filterStr)
}
