package pool

import (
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

// 只有本轮输出有确定的来源。客户端携带的历史，必须在本 Key 的连续前缀中找到凭据。
type captureHistory struct {
	owner       uint
	messages    []*dbmodel.Message
	outputStart int
	digests     map[historySlot]string
}

func (h captureHistory) restore(tx *gorm.DB, known map[string]uint) error {
	first := slices.IndexFunc(h.messages, func(m *dbmodel.Message) bool { return m.Message.Role == enum.RoleAssistant })
	if first <= 0 || h.owner == 0 {
		return nil
	}
	anchor := make([]uint, min(first, 2))
	for i := range anchor {
		anchor[i] = known[h.messages[i].CheckSum]
		if anchor[i] == 0 {
			return nil
		}
	}
	var candidates []dbmodel.Session
	if err := dao.GetSessionDAO().SessionPrefixQuery(tx, h.owner, anchor).
		Select(constant.FieldMessageIDs).Order(constant.FieldID).Find(&candidates).Error; err != nil {
		return err
	}
	ids := make(map[uint]struct{})
	for i := range candidates {
		for j, id := range candidates[i].MessageIDs {
			if j >= len(h.messages) {
				break
			}
			m := h.messages[j]
			if m.Message.Role == enum.RoleAssistant {
				ids[id] = struct{}{}
			} else if known[m.CheckSum] != id {
				break
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	previous, err := h.loadReplies(tx, lo.Keys(ids))
	if err != nil {
		return err
	}
	h.digests = make(map[historySlot]string)
	h.match(candidates, previous, known)
	return nil
}

type historySlot struct {
	index int
	model string
}

type storedReply struct {
	model, checksum, exact string
}

// 按 IN 参数数量分片。只有旧版的摘要丢失过参数和编号，才需要回读正文核对。
func (h captureHistory) loadReplies(tx *gorm.DB, ids []uint) (map[uint]storedReply, error) {
	out := make(map[uint]storedReply, len(ids))
	fields := []string{constant.FieldID, constant.FieldModelID, constant.FieldCheckSum}
	for batch := range slices.Chunk(ids, constant.SessionHistoryBatch) {
		rows, err := dao.GetMessageDAO().BatchGetByField(tx, constant.WhereFieldID, batch, fields)
		if err != nil {
			return nil, err
		}
		legacy := []uint{}
		for _, m := range rows {
			if strings.HasPrefix(m.CheckSum, constant.StoredAssistantPrefix) {
				out[m.ID] = storedReply{model: m.ModelID, checksum: m.CheckSum, exact: m.CheckSum}
			} else {
				legacy = append(legacy, m.ID)
			}
		}
		if len(legacy) == 0 {
			continue
		}
		old, err := dao.GetMessageDAO().BatchGetByField(tx, constant.WhereFieldID, legacy, constant.MessageRawFields)
		if err != nil {
			return nil, err
		}
		for _, m := range old {
			if m.Message != nil && m.Message.Role == enum.RoleAssistant {
				out[m.ID] = storedReply{model: m.ModelID, checksum: m.CheckSum,
					exact: vo.ComputeStoredMessageChecksum(m.Message, m.ModelID, h.owner)}
			}
		}
	}
	return out, nil
}

func (h captureHistory) prefixLength(ids []uint, previous map[uint]storedReply, known map[string]uint) int {
	n := min(len(ids), len(h.messages))
	for i, id := range ids[:n] {
		m := h.messages[i]
		if m.Message.Role != enum.RoleAssistant {
			if known[m.CheckSum] != id {
				return i
			}
			continue
		}
		row, ok := previous[id]
		// 已知输出只可复用同一模型的原文，不能借重试把它改归其它模型。
		if !ok || (i >= h.outputStart && row.model != m.ModelID) {
			return i
		}
		slot := historySlot{index: i, model: row.model}
		if _, cached := h.digests[slot]; !cached {
			h.digests[slot] = vo.ComputeStoredMessageChecksum(m.Message, row.model, h.owner)
		}
		if row.exact != h.digests[slot] {
			return i
		}
	}
	return n
}

// 只采用最长匹配。若两条等长证据的来源不一致，只恢复它们共同的部分。
func (h captureHistory) match(candidates []dbmodel.Session, previous map[uint]storedReply, known map[string]uint) {
	var best []uint
	var longest int
	for i := range candidates {
		ids := candidates[i].MessageIDs
		n := h.prefixLength(ids, previous, known)
		if n > longest {
			best, longest = ids[:n], n
		} else if n == longest {
			for j, id := range best {
				// 相同原文、相同模型的新旧记录有不同主键，但来源一致。
				if id != ids[j] && previous[id].model != previous[ids[j]].model {
					best = best[:j]
					break
				}
			}
		}
	}
	for i, id := range best {
		if h.messages[i].Message.Role != enum.RoleAssistant {
			continue
		}
		row := previous[id]
		h.messages[i].ModelID, h.messages[i].CheckSum = row.model, row.checksum
		known[row.checksum] = id
	}
}
