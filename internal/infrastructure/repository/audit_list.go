package repository

import (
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

// applyAuditSort 适用于无需限定表名的审计列表。
func applyAuditSort(db *gorm.DB, sort enum.Sort, sortField string) *gorm.DB {
	if sort == "" || sortField == "" {
		return db
	}
	sortField = util.SafeSortField(sortField)
	return db.Order(clause.OrderByColumn{Column: clause.Column{Name: sortField}, Desc: sort == enum.SortDesc})
}
