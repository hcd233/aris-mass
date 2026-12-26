package repository

import (
	"context"
	"time"

	"github.com/samber/lo"
	"gorm.io/gorm"

	"github.com/hcd233/aris-mass/internal/application/cronaudit/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/filter"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/dao"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/util"
)

// cronCallAuditRepository CronCallAuditRepository 的 GORM 实现
type cronCallAuditRepository struct {
	db    *gorm.DB
	dao   *dao.CronCallAuditDAO
	cache *cache.ReadCache
}

// NewCronCallAuditRepository 构造 CronCallAudit 仓储
func NewCronCallAuditRepository(db *gorm.DB, rc *cache.ReadCache) port.CronCallAuditRepository {
	return &cronCallAuditRepository{db: db, dao: dao.GetCronCallAuditDAO(), cache: rc}
}

// Save 保存 CronCallAudit
func (r *cronCallAuditRepository) Save(ctx context.Context, audit *port.CronCallAuditView) error {
	record := &dbmodel.CronCallAudit{
		CronName:      audit.CronName,
		TraceID:       audit.TraceID,
		StartedAt:     audit.StartedAt,
		EndedAt:       audit.EndedAt,
		DurationMs:    audit.DurationMs,
		Status:        audit.Status,
		TriggerSource: audit.TriggerSource,
		Message:       audit.Message,
		Metadata:      audit.Metadata,
	}
	if err := r.dao.Create(r.db.WithContext(ctx), record); err != nil {
		return ierr.Wrap(ierr.ErrDBCreate, err, "create cron call audit")
	}
	audit.ID = record.ID
	return nil
}

// List 分页列出 CronCallAudit
func (r *cronCallAuditRepository) List(ctx context.Context, param model.CommonParam, startTime, endTime time.Time, filterExp string) ([]*port.CronCallAuditView, *model.PageInfo, error) {
	if param.Page < 1 {
		param.Page = 1
	}
	if param.PageSize < 1 {
		param.PageSize = 20
	}

	sql := r.db.WithContext(ctx).Model(&dbmodel.CronCallAudit{}).
		Select(constant.CronCallAuditRepoFields).
		Where(constant.CronAuditPaginateWhereDeletedAtZero)

	if !startTime.IsZero() {
		sql = sql.Where(constant.CronAuditPaginateWhereCreatedAtGTE, startTime)
	}
	if !endTime.IsZero() {
		sql = sql.Where(constant.CronAuditPaginateWhereCreatedAtLTE, endTime)
	}

	sql, filterErr := r.applyFilter(sql, filterExp)
	if filterErr != nil {
		return nil, nil, ierr.Wrap(ierr.ErrDBQuery, filterErr, "build filter SQL")
	}
	sql = applyAuditKeyword(sql, param.Query, param.QueryFields)

	pageInfo := &model.PageInfo{Page: param.Page, PageSize: param.PageSize}
	if err := sql.Count(&pageInfo.Total).Error; err != nil {
		return nil, nil, ierr.Wrap(ierr.ErrDBQuery, err, "count cron call audits")
	}

	offset, ok := auditOffset(param.Page, param.PageSize)
	if !ok || int64(offset) >= pageInfo.Total {
		return []*port.CronCallAuditView{}, pageInfo, nil
	}
	sql = applyAuditSort(sql, param.Sort, param.SortField)
	var records []*dbmodel.CronCallAudit
	if err := sql.Limit(param.PageSize).Offset(offset).Find(&records).Error; err != nil {
		return nil, nil, ierr.Wrap(ierr.ErrDBQuery, err, "paginate cron call audits")
	}

	views := lo.Map(records, func(rec *dbmodel.CronCallAudit, _ int) *port.CronCallAuditView {
		return &port.CronCallAuditView{
			ID:            rec.ID,
			CronName:      rec.CronName,
			TraceID:       rec.TraceID,
			StartedAt:     rec.StartedAt,
			EndedAt:       rec.EndedAt,
			DurationMs:    rec.DurationMs,
			Status:        rec.Status,
			TriggerSource: rec.TriggerSource,
			Message:       rec.Message,
			Metadata:      rec.Metadata,
			CreatedAt:     rec.CreatedAt,
		}
	})
	return views, pageInfo, nil
}

// ListDistinctTypes 列出 distinct cron_name
func (r *cronCallAuditRepository) ListDistinctTypes(ctx context.Context, keyword string, startTime, endTime time.Time) ([]string, error) {
	key := readCacheKey(constant.ReadCachePurposeCronOptionType, keyword, cacheTimeBucket(startTime), cacheTimeBucket(endTime))
	return cachedSliceByKeyword(ctx, r.cache, key, keyword, func(loadCtx context.Context) ([]string, error) {
		return r.loadDistinctTypes(loadCtx, keyword, startTime, endTime)
	})
}

func (r *cronCallAuditRepository) loadDistinctTypes(ctx context.Context, keyword string, startTime, endTime time.Time) ([]string, error) {
	var types []string
	query := r.db.WithContext(ctx).Model(&dbmodel.CronCallAudit{}).
		Select(constant.CronAuditDistinctSelectType).
		Where(constant.DBConditionDeletedAtZero)

	if !startTime.IsZero() {
		query = query.Where(constant.WhereCreatedAtGTE, startTime)
	}
	if !endTime.IsZero() {
		query = query.Where(constant.WhereCreatedAtLTE, endTime)
	}
	if keyword != "" {
		query = query.Where(constant.CronAuditDistinctWhereType, "%"+util.EscapeLikePattern(keyword)+"%")
	}

	if err := query.Order(constant.CronAuditDistinctOrderType).Limit(constant.CronAuditDistinctLimit).Scan(&types).Error; err != nil {
		return nil, ierr.Wrap(ierr.ErrDBQuery, err, "list distinct cron types")
	}
	return types, nil
}

// ListDistinctStatuses 列出 distinct status
func (r *cronCallAuditRepository) ListDistinctStatuses(ctx context.Context, keyword string, startTime, endTime time.Time) ([]string, error) {
	key := readCacheKey(constant.ReadCachePurposeCronOptionStatus, keyword, cacheTimeBucket(startTime), cacheTimeBucket(endTime))
	return cachedSliceByKeyword(ctx, r.cache, key, keyword, func(loadCtx context.Context) ([]string, error) {
		return r.loadDistinctStatuses(loadCtx, keyword, startTime, endTime)
	})
}

func (r *cronCallAuditRepository) loadDistinctStatuses(ctx context.Context, keyword string, startTime, endTime time.Time) ([]string, error) {
	var statuses []string
	query := r.db.WithContext(ctx).Model(&dbmodel.CronCallAudit{}).
		Select(constant.CronAuditDistinctSelectStatus).
		Where(constant.DBConditionDeletedAtZero)

	if !startTime.IsZero() {
		query = query.Where(constant.WhereCreatedAtGTE, startTime)
	}
	if !endTime.IsZero() {
		query = query.Where(constant.WhereCreatedAtLTE, endTime)
	}
	if keyword != "" {
		query = query.Where(constant.CronAuditDistinctWhereStatus, "%"+util.EscapeLikePattern(keyword)+"%")
	}

	if err := query.Order(constant.CronAuditDistinctOrderStatus).Limit(constant.CronAuditDistinctLimit).Scan(&statuses).Error; err != nil {
		return nil, ierr.Wrap(ierr.ErrDBQuery, err, "list distinct cron statuses")
	}
	return statuses, nil
}

// applyFilter 注入 filter 条件
func (r *cronCallAuditRepository) applyFilter(db *gorm.DB, filterExp string) (*gorm.DB, error) {
	if filterExp == "" {
		return db, nil
	}
	filters, err := filter.Parse(filterExp)
	if err != nil {
		return nil, err
	}
	if len(filters) == 0 {
		return db, nil
	}
	fieldConfigs := map[string]filter.FieldConfig{
		constant.CronAuditFilterFieldType:   {SQLColumn: constant.CronAuditFilterTypeSQLColumn},
		constant.CronAuditFilterFieldStatus: {SQLColumn: constant.CronAuditFilterStatusSQLColumn},
	}
	criteria := &filter.FilterCriteria{Filters: filters, FieldConfigs: fieldConfigs}
	filterSQL, filterArgs, err := filter.ToSQL(criteria.Filters, criteria.FieldConfigs)
	if err != nil {
		return nil, err
	}
	if filterSQL != "" {
		db = db.Where(filterSQL, filterArgs...)
	}
	return db, nil
}
