package dao

import "github.com/hcd233/aris-mass/internal/common/enum"

// PageInfo 分页信息
type PageInfo struct {
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	Total    int64 `json:"total"`
}

// PageParam 列表参数
type PageParam struct {
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

// QueryParam 查询参数
type QueryParam struct {
	Query       string   `json:"query"`
	QueryFields []string `json:"queryFields"`
}

// SortParam 排序参数
type SortParam struct {
	Sort      enum.Sort `json:"sort"`
	SortField string    `json:"sortField"`
}

// CommonParam 分页查询参数
type CommonParam struct {
	PageParam
	QueryParam
	SortParam
}
