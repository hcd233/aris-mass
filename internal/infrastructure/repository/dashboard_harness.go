package repository

import (
	"context"
	"database/sql"
	_ "embed"
	"time"

	"gorm.io/gorm"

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
		// 避免大窗口的高预估成本触发数秒的即时编译。只在当前只读事务内生效。
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(constant.DashboardHarnessDisableJIT).Error; err != nil {
				return err
			}
			return tx.Raw(dashboardHarnessSQL, sessions).Find(&rows).Error
		}, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, ierr.Wrap(ierr.ErrDBQuery, err, "query dashboard harness evaluation")
		}
		return rows, nil
	}
	return cachedDashboardSlice(ctx, r.cache, key, load)
}
