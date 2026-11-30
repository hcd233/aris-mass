// Package port 运行时指标应用层端口
package port

import (
	"context"

	"github.com/hcd233/aris-mass/internal/dto"
)

// RuntimeMetricsService 运行时指标聚合查询服务
type RuntimeMetricsService interface {
	RuntimeMetrics(ctx context.Context, rangeKey string, since int64) (dto.RuntimeSeries, int64, error)
}
