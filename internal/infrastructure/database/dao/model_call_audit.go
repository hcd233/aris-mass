// Package dao ModelCallAudit DAO
package dao

import (
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
)

// ModelCallAuditDAO 模型调用审计DAO
type ModelCallAuditDAO struct {
	baseDAO[dbmodel.ModelCallAudit]
}
