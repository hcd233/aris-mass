package repository

import (
	"maps"
	"slices"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/infrastructure/database/dao"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/samber/lo"
	"gorm.io/gorm"
)

// 两个 worker 都可能在另一轮提交前读过历史。提交后只把本轮作为比较基准，不逐对扫描分叉。
type captureEvidence struct {
	*dbmodel.Session
	messages []*dbmodel.Message
	digests  map[captureSlot]string
}

type captureSlot struct {
	index int
	model string
}

func (c captureEvidence) checksum(index int, model string) string {
	slot := captureSlot{index: index, model: model}
	if sum, ok := c.digests[slot]; ok {
		return sum
	}
	sum := vo.ComputeStoredMessageChecksum(c.messages[index].Message, model, c.APIKeyID)
	c.digests[slot] = sum
	return sum
}

// 第二条恰好是助手时，已知和未确认的身份可能被第二列过滤拆开。先探测本 Key 的
// 未确认摘要，再一次按 ID 顺序锁定所需范围，避免先锁小组再扩锁。
func (c captureEvidence) anchor(tx *gorm.DB) ([]uint, error) {
	second := c.messages[1]
	if second.Message.Role != enum.RoleAssistant {
		return c.MessageIDs, nil
	}
	if second.ModelID != "" {
		sum := c.checksum(1, "")
		rows, err := dao.GetMessageDAO().BatchGetByField(
			tx,
			constant.WhereFieldCheckSum,
			[]string{sum},
			constant.MessageRepoFieldsChecksum,
		)
		if err != nil || len(rows) == 0 {
			return c.MessageIDs, err
		}
	}
	return c.MessageIDs[:1], nil
}

func (c captureEvidence) lockGroup(tx *gorm.DB) (group []*dbmodel.Session, current *dbmodel.Session, err error) {
	anchor := c.MessageIDs
	hasEvidence := c.APIKeyID != 0 && len(c.messages) >= 2 && len(c.messages) == len(c.MessageIDs)
	if hasEvidence {
		c.digests = make(map[captureSlot]string)
		anchor, err = c.anchor(tx)
		if err != nil {
			return nil, nil, err
		}
	}
	fields := append(slices.Clone(constant.SessionRepoFieldsDedup), constant.FieldModelIDs, constant.FieldScore)
	query := dao.GetSessionDAO().GroupForUpdateQuery(tx, anchor, c.APIKeyID)
	if err := query.Select(fields).Find(&group).Error; err != nil {
		return nil, nil, err
	}
	// 消息 ID 全局共享；即使查询投影或过滤回退，也不能把旁租户纳入写回。
	group = slices.DeleteFunc(group, func(s *dbmodel.Session) bool { return s.APIKeyID != c.APIKeyID })
	current, ok := lo.Find(group, func(s *dbmodel.Session) bool { return s.ID == c.ID })
	if !ok || !slices.Equal(current.MessageIDs, c.MessageIDs) || len(group) < 2 {
		// 等锁期间已被其它 worker 合并或前滚，不能拿旧快照再次写回。
		return nil, nil, nil
	}
	if hasEvidence {
		peer, err := c.uniquePeer(tx, group)
		if err != nil {
			return nil, nil, err
		}
		if peer != nil {
			current = repairPrefix(current, peer)
		}
	}
	return group, current, nil
}

// 只修正锁内的投影。先选完整直系链的 keeper，不能在这里直接把长行当作 keeper。
func repairPrefix(short, long *dbmodel.Session) *dbmodel.Session {
	if len(short.MessageIDs) > len(long.MessageIDs) {
		short, long = long, short
	}
	copy(long.MessageIDs, short.MessageIDs)
	long.ModelIDs = lo.Uniq(slices.Concat(short.ModelIDs, long.ModelIDs))
	return long
}

// 同组仅代表共用开头。沿本轮的唯一续写选最新快照，再收集其前缀，不清理旁支。
func captureChain(group []*dbmodel.Session, base *dbmodel.Session) (chain []*dbmodel.Session, latest *dbmodel.Session) {
	latest = base
	for _, s := range group {
		if len(s.MessageIDs) > len(latest.MessageIDs) && isPrefix(base.MessageIDs, s.MessageIDs) {
			latest = s
		}
	}
	chain = make([]*dbmodel.Session, 0, len(group))
	for _, s := range group {
		if isPrefix(s.MessageIDs, latest.MessageIDs) {
			chain = append(chain, s)
		} else if isPrefix(base.MessageIDs, s.MessageIDs) {
			return nil, nil
		}
	}
	return chain, latest
}

func (c captureEvidence) uniquePeer(tx *gorm.DB, group []*dbmodel.Session) (*dbmodel.Session, error) {
	ids := make(map[uint]struct{})
	for _, s := range group {
		for i := range min(len(c.messages), len(s.MessageIDs)) {
			if id := s.MessageIDs[i]; id != c.MessageIDs[i] {
				if c.messages[i].Message.Role != enum.RoleAssistant {
					break
				}
				ids[id] = struct{}{}
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	byID, err := c.loadCandidates(tx, slices.Collect(maps.Keys(ids)))
	if err != nil {
		return nil, err
	}
	var best *dbmodel.Session
	var longest int
	for _, s := range group {
		if s.ID == c.ID || s.APIKeyID != c.APIKeyID {
			continue
		}
		n, canRepair := c.match(s, byID)
		if n < longest {
			continue
		}
		// 同文不同模型的分支也参与消歧，绝不以 ID 顺序决定模型来源。
		best = nil
		if n > longest && canRepair {
			best = s
		}
		longest = n
	}
	return best, nil
}

// 旧版摘要不能证明原文相同，也不能证明不同；漏掉旧来源会把同文多模型误判为唯一。
func (c captureEvidence) loadCandidates(tx *gorm.DB, ids []uint) (map[uint]*dbmodel.Message, error) {
	byID := make(map[uint]*dbmodel.Message, len(ids))
	fields := []string{constant.FieldID, constant.FieldModelID, constant.FieldCheckSum}
	for batch := range slices.Chunk(ids, constant.SessionHistoryBatch) {
		rows, err := dao.GetMessageDAO().BatchGetByField(tx, constant.WhereFieldID, batch, fields)
		if err != nil {
			return nil, err
		}
		legacy := []uint{}
		for _, m := range rows {
			byID[m.ID] = m
			if m.ModelID != "" && !strings.HasPrefix(m.CheckSum, constant.StoredAssistantPrefix) {
				legacy = append(legacy, m.ID)
			}
		}
		if len(legacy) == 0 {
			continue
		}
		old, err := dao.GetMessageDAO().BatchGetByField(tx, constant.WhereFieldID, legacy, constant.MessageRepoFieldsContent)
		if err != nil {
			return nil, err
		}
		for _, row := range old {
			if row.Message != nil && row.Message.Role == enum.RoleAssistant {
				local := byID[row.ID]
				local.CheckSum = vo.ComputeStoredMessageChecksum(row.Message, local.ModelID, c.APIKeyID)
			}
		}
	}
	return byID, nil
}

// 返回连续原文前缀长度；仅允许较短轮次的已知助手，逐位置补齐较长轮次的未知助手。
func (c captureEvidence) match(s *dbmodel.Session, byID map[uint]*dbmodel.Message) (int, bool) {
	n := min(len(c.messages), len(s.MessageIDs))
	canRepair := len(c.messages) != len(s.MessageIDs)
	var differs bool
	for i := range n {
		if c.MessageIDs[i] == s.MessageIDs[i] {
			continue
		}
		m, other := c.messages[i], byID[s.MessageIDs[i]]
		if m.Message.Role != enum.RoleAssistant || other == nil {
			return i, false
		}
		if m.CheckSum != c.checksum(i, m.ModelID) || other.CheckSum != c.checksum(i, other.ModelID) {
			return i, false
		}
		source, target := m, other
		if len(c.messages) > n {
			source, target = other, m
		}
		differs = true
		if source.ModelID == "" || target.ModelID != "" {
			canRepair = false
		}
	}
	return n, differs && canRepair
}
