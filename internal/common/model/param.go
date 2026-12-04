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
//
// SortField 必须带 query 标签：huma 只认 path/query/header/form/cookie 这类来源标签，
// 只有 json 标签时该字段会被静默忽略、永远零值。嵌入本结构的 HTTP DTO 还必须在
// 应用层用白名单校验 SortField，否则任意列名会直接进 ORDER BY 造成数据库报错。
type SortParam struct {
	Sort      enum.Sort `query:"sort" enum:"asc,desc"`
	SortField string    `query:"sortField" maxLength:"50"`
}

// CommonParam 分页查询参数
type CommonParam struct {
	PageParam
	QueryParam
	SortParam
}
