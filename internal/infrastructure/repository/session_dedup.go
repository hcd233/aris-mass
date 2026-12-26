// Package repository Session 前缀去重算法与写回
//
// 自 internal/cron/session_dedup.go 提取（2026-08-29）：前缀去重在 session 插入
// 事务提交后实时执行（internal/infrastructure/pool/store_pool.go），cron 仅承担
// terminal 终态清理。
package repository

import (
	"cmp"
	"slices"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/dao"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/samber/lo"
	"gorm.io/gorm"
)

// MergeResult 表示Session去重后的合并结果
type MergeResult struct {
	// RedundantIDs 需要删除的Session ID列表
	RedundantIDs []uint
	// MergeMapping 长Session ID -> 需要合并的ToolIDs（来自被删除的短Session）
	MergeMapping map[uint]map[uint]struct{}
}

// sessionEntry 用于表示Session在去重过程中的内部数据结构
type sessionEntry struct {
	id         uint
	messageIDs []uint
	toolIDs    []uint
}

// FindRedundantSessions 查找冗余 Session 并给出 ToolIDs 合并映射（纯前缀规则）
//
// 算法：
//
//  1. 按（归属 API Key, 首个 message ID）分组（同一租户下同一对话的快照集合），
//     组内按 MessageIDs 长度降序、ID 升序排列
//
//  2. 组内按字典序合并连续的前缀区间：成员若是某个 keeper 的前缀则判为冗余，
//     ToolIDs 并入首个匹配的 keeper；否则自身成为新 keeper（处理对话分叉）
//
//     同一对话的所有快照必然共享首个 message ID：每次请求都把完整对话历史按 checksum
//     去重后落库，历史消息复用同一行，故第 k 轮的 MessageIDs 是第 k+1 轮的前缀。
//     跨组不可能存在冗余关系；单组排序后只需线性次前缀比较。
//
//     归属必须进组键：messages 表按 checksum **全局**去重（表上没有归属列），
//     两个用户的首条消息内容相同时会复用同一 message 行，只按首条消息 ID 分组
//     会把不同租户的快照判成同一段对话，进而软删他人会话或把内容写进他人行。
//
//     MessageIDs 为空的 session 被跳过，不参与去重。
//
//     - 返回 MergeResult：包含需要删除的 Session ID 和 ToolIDs 合并映射
func FindRedundantSessions(sessions []*dbmodel.Session) MergeResult {
	result := MergeResult{
		RedundantIDs: make([]uint, 0),
		MergeMapping: make(map[uint]map[uint]struct{}),
	}

	groups := groupByOwnerAndFirstMessageID(sessions)
	for _, entries := range groups {
		resolveGroup(entries, &result)
	}

	return result
}

// sessionGroupKey 会话去重分组键（归属 API Key + 首条消息 ID）
//
//	归属进键是租户隔离的硬要求，见 FindRedundantSessions 的分组说明。
type sessionGroupKey struct {
	apiKeyID       uint
	firstMessageID uint
}

// groupByOwnerAndFirstMessageID 按（归属 API Key, 首个 message ID）分组，组内按 MessageIDs 长度降序、ID 升序排列
func groupByOwnerAndFirstMessageID(sessions []*dbmodel.Session) map[sessionGroupKey][]sessionEntry {
	groups := make(map[sessionGroupKey][]sessionEntry)

	for _, s := range sessions {
		if len(s.MessageIDs) == 0 {
			continue
		}
		key := sessionGroupKey{apiKeyID: s.APIKeyID, firstMessageID: s.MessageIDs[0]}
		groups[key] = append(groups[key], sessionEntry{
			id:         s.ID,
			messageIDs: s.MessageIDs,
			toolIDs:    s.ToolIDs,
		})
	}

	for _, entries := range groups {
		slices.SortFunc(entries, func(a, b sessionEntry) int {
			if len(a.messageIDs) != len(b.messageIDs) {
				return len(b.messageIDs) - len(a.messageIDs)
			}
			return cmp.Compare(a.id, b.id)
		})
	}

	return groups
}

// resolveGroup 中 entries 的下标即保留优先级（越小越优先）。相同前缀按字典序连续，
// 同一快照的较早 ID 排在区间末尾。自右向左只访问直接子区间，不逐对比较所有分叉。
func resolveGroup(entries []sessionEntry, result *MergeResult) {
	n := len(entries)
	if n < 2 {
		return
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(slices.Compare(entries[a].messageIDs, entries[b].messageIDs), cmp.Compare(b, a))
	})
	end := make([]int, n)
	best := make([]int, n)
	for i := n - 1; i >= 0; i-- {
		idx := order[i]
		best[idx] = idx
		j := i + 1
		for j < n && isPrefix(entries[idx].messageIDs, entries[order[j]].messageIDs) {
			best[idx] = min(best[idx], best[order[j]])
			j = end[j]
		}
		end[i] = j
	}
	for i, e := range entries {
		if best[i] == i {
			continue
		}
		keeper := entries[best[i]]
		result.RedundantIDs = append(result.RedundantIDs, e.id)
		mergeToolIDsIntoMapping(result.MergeMapping, keeper.id, keeper.toolIDs, e.toolIDs)
	}
}

// isPrefix 判断 short 是否是 long 的前缀
//
//	长度比较先做 O(1) 剪枝，避免无谓的逐元素比较。
func isPrefix(short, long []uint) bool {
	if len(short) > len(long) {
		return false
	}
	return slices.Equal(long[:len(short)], short)
}

// FindSessionTarget 返回同组中承接本轮快照的既有会话；nil 表示没有会话可续写
//
// 只认「既有会话是新快照的前缀」这一种关系：同组内最长者优先（等长取 ID 最小），
// 保证同一段对话始终落在同一行上。新快照被既有会话包含（重试/补发旧轮次）或与
// 既有会话无前缀关系（对话分叉）时返回 nil，由 FindRedundantSessions 按既有规则处理。
//
// 归属在函数内二次校验（纵深防御）：调用方的组查询已按 API Key 过滤，但 messages 表
// 按 checksum 全局去重会让不同用户的首条消息落在同一行，一旦哪里漏了过滤，
// 前缀判定就会跨租户命中——这道判断保证「绝不把本轮快照写进他人的会话行」。
//
//   - sessions：同组会话（不含本轮新行）
//   - apiKeyID：本轮快照的归属 API Key ID
//   - messageIDs：本轮快照的消息 ID 列表
//   - 返回 *dbmodel.Session：承接本轮快照的会话；nil 表示保留新行
func FindSessionTarget(sessions []*dbmodel.Session, apiKeyID uint, messageIDs []uint) *dbmodel.Session {
	var target *dbmodel.Session
	for _, s := range sessions {
		if s.APIKeyID != apiKeyID || len(s.MessageIDs) == 0 || !isPrefix(s.MessageIDs, messageIDs) {
			continue
		}
		if target == nil {
			target = s
			continue
		}
		longer := len(s.MessageIDs) > len(target.MessageIDs)
		earlierTie := len(s.MessageIDs) == len(target.MessageIDs) && s.ID < target.ID
		if longer || earlierTie {
			target = s
		}
	}
	return target
}

// mergeToolIDsIntoMapping 将 target 和 source 的 ToolIDs 合并到 mapping 中指定 targetID 的条目
func mergeToolIDsIntoMapping(mapping map[uint]map[uint]struct{}, targetID uint, targetToolIDs, sourceToolIDs []uint) {
	if len(targetToolIDs) == 0 && len(sourceToolIDs) == 0 {
		return
	}
	if mapping[targetID] == nil {
		mapping[targetID] = make(map[uint]struct{})
	}
	for _, tid := range targetToolIDs {
		mapping[targetID][tid] = struct{}{}
	}
	for _, tid := range sourceToolIDs {
		mapping[targetID][tid] = struct{}{}
	}
}

// ApplyMergeResult 在单个事务内写回 ToolIDs 合并结果并软删冗余 Session
//
// 原子性是必需的：若 tool_ids 更新失败却仍执行删除，被删 session 的 tool 引用
// 会永久丢失。任一步骤失败即整体回滚。
//
//   - 返回 int：成功合并 ToolIDs 的 Session 数
func ApplyMergeResult(db *gorm.DB, sessionDAO *dao.SessionDAO, result MergeResult) (int, error) {
	touchedIDs := []uint{}
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		touchedIDs, err = applyMergeInTx(tx, sessionDAO, result)
		return err
	})
	if err != nil {
		return 0, err
	}
	return len(touchedIDs), nil
}

// applyMergeInTx 在 ApplyMergeResult 已开启的事务内执行合并写回。
//
// tool_ids 列为 text 类型（GORM serializer:json），Updates(map) 不触发序列化，
// 必须显式 sonic.MarshalString 后存 JSON 字符串。
//
//   - 返回 []uint：被更新过 tool_ids 的 Session ID（调用方据此失效详情缓存）
func applyMergeInTx(tx *gorm.DB, sessionDAO *dao.SessionDAO, result MergeResult) ([]uint, error) {
	touchedIDs := make([]uint, 0, len(result.MergeMapping))
	for sessionID, toolIDSet := range result.MergeMapping {
		if len(toolIDSet) == 0 {
			continue
		}

		// 将集合转换为排序后的切片，保证写入内容稳定
		mergedToolIDs := lo.Keys(toolIDSet)
		slices.Sort(mergedToolIDs)

		toolIDsJSON, err := sonic.MarshalString(mergedToolIDs)
		if err != nil {
			return nil, err
		}
		if err := sessionDAO.Update(tx, &dbmodel.Session{ID: sessionID}, map[string]any{
			constant.FieldToolIDs: toolIDsJSON,
		}); err != nil {
			return nil, err
		}
		touchedIDs = append(touchedIDs, sessionID)
	}

	if err := sessionDAO.BatchDeleteByField(tx, constant.WhereFieldID, result.RedundantIDs); err != nil {
		return nil, err
	}

	return touchedIDs, nil
}

// DeduplicateSessionGroup 在单个短事务内锁定同组会话，把本轮快照合并回既有会话
//
// 由 session 插入路径在主事务提交后调用（store_pool）：组行 FOR UPDATE 串行化
// 同组并发写入。只合并本轮可验证的直系前缀，把最新快照写回唯一评分行或最早行，
// 保留稳定的会话 ID 与分享；多个评分或续写分叉无法无损归并时保留原行。
//
// 组键含归属 API Key：跨 Key 续聊不会命中同组，会各自保留一行（ID 仍是稳定的，
// 只是不跨 Key 合并），这是为避免 messages 表 checksum 全局去重导致的跨租户合并。
//
//   - session：本轮已提交的新行
//   - 返回 int：软删的冗余会话数
//   - 返回 []uint：本轮被改写或软删的 Session ID（keeper、合并容器与被删冗余行），调用方据此失效详情缓存
func DeduplicateSessionGroup(db *gorm.DB, session *dbmodel.Session) (deduped int, touchedIDs []uint, err error) {
	return DeduplicateCapture(db, session, nil)
}

// DeduplicateCapture 在提交后补齐乱序轮次的助手归属，再执行会话前缀去重。
// messages 按 session.MessageIDs 排列；冲突插入后消息结构体的 ID 不可信。
func DeduplicateCapture(
	db *gorm.DB,
	session *dbmodel.Session,
	messages []*dbmodel.Message,
) (deduped int, touchedIDs []uint, err error) {
	if len(session.MessageIDs) == 0 {
		return 0, nil, nil
	}

	touchedIDs = []uint{}
	err = db.Transaction(func(tx *gorm.DB) error {
		capture := captureEvidence{Session: session, messages: messages}
		group, base, findErr := capture.lockGroup(tx)
		if findErr != nil || base == nil {
			return findErr
		}
		chain, latest := captureChain(group, base)
		if len(chain) < 2 {
			return nil
		}
		// 锁查询已按 ID 升序。优先保留唯一评分行，否则保留最早的分享身份。
		keeper := chain[0]
		for _, row := range chain[1:] {
			if row.Score == nil {
				continue
			}
			if keeper.Score != nil {
				return nil
			}
			keeper = row
		}
		if err := capture.writeChain(tx, chain, keeper, latest); err != nil {
			return err
		}
		touchedIDs = lo.Map(chain, func(s *dbmodel.Session, _ int) uint { return s.ID })
		deduped = len(chain) - 1
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	return deduped, touchedIDs, nil
}

func (c captureEvidence) writeChain(tx *gorm.DB, chain []*dbmodel.Session, keeper, latest *dbmodel.Session) error {
	// 只有较短轮的回调先执行且需要前滚时，才回读另一个快照的大列。
	if len(keeper.MessageIDs) < len(latest.MessageIDs) {
		source := c.Session
		if latest.ID != c.ID {
			var err error
			source, err = dao.GetSessionDAO().Get(tx, &dbmodel.Session{ID: latest.ID, APIKeyID: c.APIKeyID},
				[]string{constant.FieldQuestions, constant.FieldMetadata})
			if err != nil {
				return err
			}
		}
		latest.Questions, latest.Metadata = source.Questions, source.Metadata
	}
	redundant := make([]uint, 0, len(chain)-1)
	for _, s := range chain {
		if s != keeper {
			redundant = append(redundant, s.ID)
		}
		if s != latest && s != keeper {
			latest.ToolIDs = append(latest.ToolIDs, s.ToolIDs...)
		}
	}
	if err := writeBackSnapshot(tx, keeper, latest); err != nil {
		return err
	}
	for batch := range slices.Chunk(redundant, constant.SessionHistoryBatch) {
		if err := dao.GetSessionDAO().BatchDeleteByField(tx, constant.WhereFieldID, batch); err != nil {
			return err
		}
	}
	return nil
}

// writeBackSnapshot 把本轮快照写回既有会话，保留其 ID、评分与创建时间
//
// 等长重试只合并工具；长行自身是 keeper 时还需原位保存补齐的消息及模型引用。
// 续写到短行则把消息/提问/模型/元数据整体前滚。
// tool_ids 等列为 text 类型（GORM serializer:json），Updates(map) 不触发序列化，
// 必须显式 sonic.MarshalString 后存 JSON 字符串。
//
//   - keeper：承接快照的既有会话
//   - snapshot：本轮已提交的新行
func writeBackSnapshot(tx *gorm.DB, keeper, snapshot *dbmodel.Session) error {
	fields := map[string]any{
		constant.FieldToolIDs: unionIDs(keeper.ToolIDs, snapshot.ToolIDs),
	}
	if keeper == snapshot || len(snapshot.MessageIDs) > len(keeper.MessageIDs) {
		fields[constant.FieldMessageIDs] = snapshot.MessageIDs
		fields[constant.FieldModelIDs] = snapshot.ModelIDs
	}
	if len(snapshot.MessageIDs) > len(keeper.MessageIDs) {
		fields[constant.FieldQuestions] = snapshot.Questions
		fields[constant.FieldMetadata] = snapshot.Metadata
	}

	updates := make(map[string]any, len(fields))
	for column, value := range fields {
		payload, err := sonic.MarshalString(value)
		if err != nil {
			return err
		}
		updates[column] = payload
	}
	return dao.GetSessionDAO().Update(tx, &dbmodel.Session{ID: keeper.ID}, updates)
}

// unionIDs 合并多组 ID、去重并排序，保证写入内容稳定
func unionIDs(lists ...[]uint) []uint {
	merged := lo.Uniq(slices.Concat(lists...))
	slices.Sort(merged)
	return merged
}
