package command

import (
	"context"

	"github.com/hcd233/aris-mass/internal/application/cronmgmt/port"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// triggerCronJobHandler 手动触发 CronJob 处理器
type triggerCronJobHandler struct {
	manager port.CronManager
}

// NewTriggerCronJobHandler 构造手动触发 CronJob 处理器
func NewTriggerCronJobHandler(manager port.CronManager) port.TriggerCronJobHandler {
	return &triggerCronJobHandler{manager: manager}
}

// Handle 处理手动触发 CronJob 请求
func (h *triggerCronJobHandler) Handle(ctx context.Context, name string) error {
	if h.manager == nil {
		return ierr.New(ierr.ErrInternal, "cron manager not initialized")
	}
	return h.manager.Trigger(name)
}
