package repository

import (
	"context"
	_ "embed"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/modelcall"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
)

//go:embed dashboard_harness.sql
var dashboardHarnessSQL string

// QueryHarnessEvaluation 只将分组计数带出数据库。先限制会话范围，再展开消息序列。
func (r *dashboardRepository) QueryHarnessEvaluation(
	ctx context.Context,
	apiKeyIDs []uint,
	start, end time.Time,
	rulesFingerprint string,
) ([]*modelcall.DashboardHarnessRow, error) {
	if isEmptyScope(apiKeyIDs) {
		return []*modelcall.DashboardHarnessRow{}, nil
	}
	key := readCacheKey(
		constant.ReadCachePurposeDashboardHarness,
		cacheScopeIDs(apiKeyIDs),
		start.UTC(),
		end.UTC(),
		rulesFingerprint,
	)
	load := func(loadCtx context.Context) ([]*modelcall.DashboardHarnessRow, error) {
		queryCtx, cancel := context.WithTimeout(loadCtx, constant.DashboardHarnessTimeout)
		defer cancel()
		db := r.db.WithContext(queryCtx)
		// 续聊会覆盖原会话行，不能拿截止后更新的消息冒充过去的快照。
		sessions := db.Model(&dbmodel.Session{}).
			Select("id, message_ids, COALESCE("+constant.SessionHarnessResolveSQL+", ?) AS name", constant.AgentHarnessOther).
			Where(constant.DBConditionDeletedAtZero).
			Where(constant.WhereCreatedAtGTE, start).
			Where(constant.FieldCreatedAt+" < ?", end).
			Where(constant.WhereUpdatedAtLT, end)
		if len(apiKeyIDs) > 0 {
			sessions = sessions.Where(constant.FieldAPIKeyID+" IN ?", apiKeyIDs)
		}
		rows := []*modelcall.DashboardHarnessRow{}
		if err := db.Raw(dashboardHarnessSQL, sessions).Find(&rows).Error; err != nil {
			return nil, ierr.Wrap(ierr.ErrDBQuery, err, "query dashboard harness evaluation")
		}
		return rows, nil
	}
	return cachedDashboardSlice(ctx, r.cache, key, load)
}
