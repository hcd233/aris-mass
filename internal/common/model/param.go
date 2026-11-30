package model

import "github.com/hcd233/aris-mass/internal/common/enum"

// PageInfo 分页信息
type PageInfo struct {
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	Total    int64 `json:"total"`
}

// PageParam 列表参数
type PageParam struct {
	Page     int `query:"page" required:"true" minimum:"1"`
	PageSize int `query:"pageSize" required:"true" minimum:"1" maximum:"500"`
}

// QueryParam 查询参数
type QueryParam struct {
	Query       string   `query:"query" maxLength:"100"`
	QueryFields []string // 由应用层指定查询字段，不暴露为 HTTP 参数
}

// SortParam 排序参数
type SortParam struct {
	Sort      enum.Sort `query:"sort" enum:"asc,desc"`
	SortField string    `json:"sortField"`
}

// CommonParam 分页查询参数
type CommonParam struct {
	PageParam
	QueryParam
	SortParam
}
