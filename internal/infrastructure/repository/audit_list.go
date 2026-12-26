package repository

import (
	"math"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/util"
)

// applyAuditKeyword 将应用层指定列的匹配条件放在同一组内，避免 OR 绕过权限和时间范围。
func applyAuditKeyword(db *gorm.DB, query string, fields []string) *gorm.DB {
	if query == "" {
		return db
	}
	fields = lo.Without(fields, "")
	if len(fields) == 0 {
		return db
	}
	like := "%" + util.EscapeLikePattern(query) + "%"
	match := db.Session(&gorm.Session{NewDB: true}).Where(fields[0]+constant.SqlLikeEscapeSuffix, like)
	for _, field := range fields[1:] {
		match = match.Or(field+constant.SqlLikeEscapeSuffix, like)
	}
	return db.Where(match)
}

// auditOffset 在乘法之前检查范围。缓存的总数可能滞后，不能用它隐藏刚发生的调用。
func auditOffset(page, size int) (int, bool) {
	if page < 1 || size < 1 || page-1 > math.MaxInt/size {
		return 0, false
	}
	return (page - 1) * size, true
}

// applyAuditSort 用唯一键固定同值记录和未指定排序时的次序。
func applyAuditSort(db *gorm.DB, sort enum.Sort, sortField string) *gorm.DB {
	field := util.SafeSortField(sortField)
	if sort != "" && field != "" {
		db = db.Order(clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: field}, Desc: sort == enum.SortDesc})
		if field == constant.FieldID {
			return db
		}
	}
	return db.Order(clause.OrderByColumn{Column: clause.Column{Table: clause.CurrentTable, Name: constant.FieldID}, Desc: true})
}
