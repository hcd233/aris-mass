// Package dao Message DAO
package dao

import (
	"strconv"
	"time"

	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

// MessageDAO 消息数据访问对象
type SessionDAO struct {
	baseDAO[dbmodel.Session]
}

// SessionPurgeView 软删除清理所需的会话数据视图
type SessionPurgeView struct {
	ID         uint
	MessageIDs []uint
	ToolIDs    []uint
}

// SessionTerminalScanView 终态清理窗口扫描所需的会话数据视图
//
//	cron 包不允许依赖 dbmodel（lintconv architecture.database_model_dependency），
//	窗口扫描类查询经此视图暴露。
type SessionTerminalScanView struct {
	ID         uint
	MessageIDs []uint
}

// FindAllForPurge 查询会话数据用于软删除清理
func (dao *SessionDAO) FindAllForPurge(db *gorm.DB, softDeleted bool) ([]SessionPurgeView, error) {
	var models []*dbmodel.Session
	query := db
	if softDeleted {
		query = query.Unscoped().Where(constant.DBConditionDeletedAtNotZero)
	} else {
		query = query.Where(constant.DBConditionDeletedAtZero)
	}
	if err := query.Find(&models).Error; err != nil {
		return nil, err
	}
	views := lo.Map(models, func(m *dbmodel.Session, _ int) SessionPurgeView {
		return SessionPurgeView{ID: m.ID, MessageIDs: m.MessageIDs, ToolIDs: m.ToolIDs}
	})
	return views, nil
}

// SessionPrefixQuery 只取同一 Key 下具备相同开头的活跃候选。首列保留表达式索引，
// 其余列用于隔离共用系统提示的分叉；短于过滤条件的旧快照仍须由前缀算法复核。
func (dao *SessionDAO) SessionPrefixQuery(db *gorm.DB, apiKeyID uint, ids []uint) *gorm.DB {
	query := db.Model(&dbmodel.Session{}).
		Where(constant.DBConditionDeletedAtZero).
		Where(constant.WhereAPIKeyIDEquals, apiKeyID)
	if len(ids) == 0 {
		return query.Where(constant.SessionNoCandidates)
	}
	first, second := constant.SessionFirstMessageIDCondition, constant.SessionSecondMessageIDCondition
	if db.Name() == constant.SQLiteDialectName {
		first, second = constant.SQLiteSessionFirstMessage, constant.SQLiteSessionSecondMessage
	}
	query = query.Where(first, strconv.FormatUint(uint64(ids[0]), 10))
	if len(ids) > 1 {
		query = query.Where(second, strconv.FormatUint(uint64(ids[1]), 10))
	}
	return query
}

// GroupForUpdateQuery 统一锁顺序，避免并发续写在共享前缀上逆序持锁。
func (dao *SessionDAO) GroupForUpdateQuery(db *gorm.DB, ids []uint, apiKeyID uint) *gorm.DB {
	return dao.SessionPrefixQuery(db, apiKeyID, ids).
		Select(constant.SessionRepoFieldsDedup).
		Order(constant.FieldID).
		Clauses(clause.Locking{Strength: constant.DBLockStrengthUpdate})
}

// FindGroupForUpdate 仅锁定可能互为前缀的同租户候选。
func (dao *SessionDAO) FindGroupForUpdate(db *gorm.DB, ids []uint, apiKeyID uint) ([]*dbmodel.Session, error) {
	var models []*dbmodel.Session
	if len(ids) == 0 {
		return models, nil
	}
	if err := dao.GroupForUpdateQuery(db, ids, apiKeyID).Find(&models).Error; err != nil {
		return nil, err
	}
	return models, nil
}

// CreatedSinceQuery 构造 24h 窗口扫描查询（不执行）
//
//   - since：创建时间下界
//   - idleBefore：最近更新时间上界（排除仍在续写的会话）
func (dao *SessionDAO) CreatedSinceQuery(db *gorm.DB, since, idleBefore time.Time) *gorm.DB {
	return db.Select(constant.SessionRepoFieldsTerminalScan).
		Where(constant.DBConditionDeletedAtZero).
		Where(constant.WhereCreatedAtGTE, since).
		Where(constant.WhereUpdatedAtLT, idleBefore)
}

// FindCreatedSince 查询指定时间之后创建、且已空闲的活跃会话（终态清理扫描窗口）
//
//		依赖 idx_sessions_created_at（Session 模型重声明 CreatedAt 挂 tag，AutoMigrate 自动建）。
//		续写回写会刷新 updated_at，idleBefore 让进行中的会话不进扫描，避免误删后 ID 漂移。
//
//	  - since：创建时间下界
//	  - idleBefore：最近更新时间上界
func (dao *SessionDAO) FindCreatedSince(db *gorm.DB, since, idleBefore time.Time) ([]SessionTerminalScanView, error) {
	var models []*dbmodel.Session
	if err := dao.CreatedSinceQuery(db, since, idleBefore).Find(&models).Error; err != nil {
		return nil, err
	}
	views := lo.Map(models, func(m *dbmodel.Session, _ int) SessionTerminalScanView {
		return SessionTerminalScanView{ID: m.ID, MessageIDs: m.MessageIDs}
	})
	return views, nil
}
