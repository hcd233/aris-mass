package vo

import (
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// APIKeyQuota API Key 配额值对象
//
// 表示每个用户可持有的最大 API Key 数量。配额超出由聚合根自身校验。
type APIKeyQuota struct {
	max int
}

// NewAPIKeyQuota 创建配额值对象
func NewAPIKeyQuota(maxQuota int) (APIKeyQuota, error) {
	if maxQuota <= 0 {
		return APIKeyQuota{}, ierr.New(ierr.ErrValidation, "API key quota must be greater than 0")
	}
	return APIKeyQuota{max: maxQuota}, nil
}

// DefaultAPIKeyQuota 返回默认配额（来自 constant.APIKeyMaxCount）
func DefaultAPIKeyQuota() APIKeyQuota {
	q, _ := NewAPIKeyQuota(constant.APIKeyMaxCount) //nolint:errcheck // constant.APIKeyMaxCount is always valid
	return q
}

// Allows 判断在当前已有数量下是否允许新建
func (q APIKeyQuota) Allows(existing int64) bool {
	return existing < int64(q.max)
}
