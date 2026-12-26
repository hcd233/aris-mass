// Package pool 协程池管理器
package pool

import (
	"context"
	"maps"

	"github.com/alitto/pond/v2"
	demoaccessauditport "github.com/hcd233/aris-mass/internal/application/demoaccessaudit/port"
	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/domain/modelcall"
	"github.com/hcd233/aris-mass/internal/infrastructure/blobstore"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/dao"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/samber/lo"
	"gorm.io/gorm"
)

// PoolManager 全局协程池管理器
type PoolManager struct {
	db                  *gorm.DB
	auditRepo           modelcall.AuditRepository
	demoAccessAuditRepo demoaccessauditport.DemoAccessAuditRepository
	sessionCache        sessionport.SessionDetailCache
	externalizer        *blobstore.Externalizer
	storePool           pond.Pool
	agentPool           pond.Pool
}

// NewPoolManager 创建协程池管理器。
//
//   - auditRepo：审计写聚合仓储（审计落库统一经此聚合）
//   - demoAccessAuditRepo：Demo 访问审计仓储
//   - sessionCache：会话详情缓存（续写后失效，可为 nil）
//   - externalizer：消息图片外置器（为 nil 时图片以 base64 落库）
func NewPoolManager(
	db *gorm.DB,
	auditRepo modelcall.AuditRepository,
	demoAccessAuditRepo demoaccessauditport.DemoAccessAuditRepository,
	sessionCache sessionport.SessionDetailCache,
	externalizer *blobstore.Externalizer,
) *PoolManager {
	return &PoolManager{
		db:                  db,
		auditRepo:           auditRepo,
		demoAccessAuditRepo: demoAccessAuditRepo,
		sessionCache:        sessionCache,
		externalizer:        externalizer,
		storePool:           pond.NewPool(config.Pool.Store.Workers, pond.WithQueueSize(config.Pool.Store.QueueSize)),
		agentPool:           pond.NewPool(config.Pool.Agent.Workers, pond.WithQueueSize(config.Pool.Agent.QueueSize)),
	}
}

func (pm *PoolManager) StopWithContext(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		pm.Stop()
	}()
	select {
	case <-done:
		logger.Logger().Info("[Pool] Pool manager stopped")
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// loadMessageIDsByChecksum 按 checksum 批量查询消息，返回 checksum → ID 映射
func loadMessageIDsByChecksum(tx *gorm.DB, messageDAO *dao.MessageDAO, checksums []string) (map[string]uint, error) {
	rows, err := messageDAO.BatchGetByField(tx, constant.WhereFieldCheckSum, checksums, constant.MessageRepoFieldsChecksum)
	if err != nil {
		return nil, err
	}
	return lo.SliceToMap(rows, func(m *dbmodel.Message) (string, uint) { return m.CheckSum, m.ID }), nil
}

// loadToolIDsByChecksum 按 checksum 批量查询工具，返回 checksum → ID 映射
func loadToolIDsByChecksum(tx *gorm.DB, toolDAO *dao.ToolDAO, checksums []string) (map[string]uint, error) {
	rows, err := toolDAO.BatchGetByField(tx, constant.WhereFieldCheckSum, checksums, constant.ToolRepoFieldsChecksum)
	if err != nil {
		return nil, err
	}
	return lo.SliceToMap(rows, func(t *dbmodel.Tool) (string, uint) { return t.CheckSum, t.ID }), nil
}

// checksumIDsInOrder 按输入顺序取出 ID
//
//	任一 checksum 未能映射到有效 ID 即返回错误，使事务回滚。
//	绝不能返回零值 ID——那会让 session 的 message_ids / tool_ids 写入 0 这类悬空引用。
func checksumIDsInOrder(checksums []string, idByChecksum map[string]uint) ([]uint, error) {
	ids := make([]uint, len(checksums))
	for i, checksum := range checksums {
		id := idByChecksum[checksum]
		if id == 0 {
			return nil, ierr.Newf(ierr.ErrDBCreate, "dedup insert left checksum %s unresolved", checksum)
		}
		ids[i] = id
	}
	return ids, nil
}

// deduplicateAndStoreMessages 批量去重并存储消息
//
//	使用 IN 查询一次性获取已存在的消息，批量创建不存在的消息，保持原始顺序返回 ID 列表。
//	插入挂 ON CONFLICT DO NOTHING：并发下被跳过的行不会出现在 RETURNING 结果里，
//	GORM 回填的 ID 可能与结构体顺序错位，因此插入后按 checksum 统一重新查询映射。
func (pm *PoolManager) deduplicateAndStoreMessages(tx *gorm.DB, history captureHistory) ([]uint, error) {
	messages := history.messages
	if len(messages) == 0 {
		return []uint{}, nil
	}

	messageDAO := dao.GetMessageDAO()
	checksums := lo.Map(messages, func(m *dbmodel.Message, _ int) string { return m.CheckSum })

	existingMap, err := loadMessageIDsByChecksum(tx, messageDAO, checksums)
	if err != nil {
		return nil, err
	}

	if err := history.restore(tx, existingMap); err != nil {
		return nil, err
	}
	for i, m := range messages {
		checksums[i] = m.CheckSum
	}

	newMessages := lo.UniqBy(lo.Filter(messages, func(m *dbmodel.Message, _ int) bool {
		_, exists := existingMap[m.CheckSum]
		return !exists
	}), func(m *dbmodel.Message) string { return m.CheckSum })

	if len(newMessages) > 0 {
		if err := messageDAO.BatchCreate(tx.Clauses(messageDAO.ChecksumConflict()), newMessages); err != nil {
			return nil, err
		}
		if err := mergeCreatedMessageIDs(tx, messageDAO, existingMap, newMessages); err != nil {
			return nil, err
		}
	}

	return checksumIDsInOrder(checksums, existingMap)
}

// mergeCreatedMessageIDs 把新插入消息的 ID 合并进映射
//
//	不信任 ON CONFLICT DO NOTHING 后 GORM 回填的 ID：PostgreSQL 只返回实际插入的行，
//	按切片顺序回填会在中间存在冲突行时把后续行的 ID 错位。统一按 checksum 重新查询。
func mergeCreatedMessageIDs(tx *gorm.DB, messageDAO *dao.MessageDAO, idByChecksum map[string]uint, created []*dbmodel.Message) error {
	checksums := lo.Map(created, func(m *dbmodel.Message, _ int) string { return m.CheckSum })
	refetched, err := loadMessageIDsByChecksum(tx, messageDAO, checksums)
	if err != nil {
		return err
	}
	maps.Copy(idByChecksum, refetched)
	return nil
}

// deduplicateAndStoreTools 批量去重并存储工具
//
//	使用 IN 查询一次性获取已存在的工具，批量创建不存在的工具，保持原始顺序返回 ID 列表。
//	插入挂 ON CONFLICT DO NOTHING：并发下被跳过的行不会出现在 RETURNING 结果里，
//	GORM 回填的 ID 可能与结构体顺序错位，因此插入后按 checksum 统一重新查询映射。
func (pm *PoolManager) deduplicateAndStoreTools(tx *gorm.DB, tools []*dbmodel.Tool) ([]uint, error) {
	if len(tools) == 0 {
		return []uint{}, nil
	}

	toolDAO := dao.GetToolDAO()
	checksums := lo.Map(tools, func(t *dbmodel.Tool, _ int) string { return t.CheckSum })

	existingMap, err := loadToolIDsByChecksum(tx, toolDAO, checksums)
	if err != nil {
		return nil, err
	}

	newTools := lo.UniqBy(lo.Filter(tools, func(t *dbmodel.Tool, _ int) bool {
		_, exists := existingMap[t.CheckSum]
		return !exists
	}), func(t *dbmodel.Tool) string { return t.CheckSum })

	if len(newTools) > 0 {
		if err := toolDAO.BatchCreate(tx.Clauses(toolDAO.ChecksumConflict()), newTools); err != nil {
			return nil, err
		}
		if err := mergeCreatedToolIDs(tx, toolDAO, existingMap, newTools); err != nil {
			return nil, err
		}
	}

	return checksumIDsInOrder(checksums, existingMap)
}

// mergeCreatedToolIDs 把新插入工具的 ID 合并进映射
//
//	语义与 mergeCreatedMessageIDs 一致，见其说明。
func mergeCreatedToolIDs(tx *gorm.DB, toolDAO *dao.ToolDAO, idByChecksum map[string]uint, created []*dbmodel.Tool) error {
	checksums := lo.Map(created, func(t *dbmodel.Tool, _ int) string { return t.CheckSum })
	refetched, err := loadToolIDsByChecksum(tx, toolDAO, checksums)
	if err != nil {
		return err
	}
	maps.Copy(idByChecksum, refetched)
	return nil
}

// Stop 停止所有协程池并等待已提交任务完成
//
//	先排空 store 池（落库任务会向图片上传池提交新图），再停图片上传池：
//	上传池剩余的图片不再压缩上传，直接写成 pending 行由重试任务补传。
func (pm *PoolManager) Stop() {
	if pm.storePool != nil {
		pm.storePool.StopAndWait()
	}
	if pm.externalizer != nil {
		pm.externalizer.Stop()
	}
	if pm.agentPool != nil {
		pm.agentPool.StopAndWait()
	}
}
