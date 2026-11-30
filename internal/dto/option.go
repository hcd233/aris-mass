// Package dto Option List DTO
package dto

import "time"

// AuditOptionListReq 审计筛选选项请求
type AuditOptionListReq struct {
	Field     string    `query:"field" required:"true" enum:"user,model,status,ua" doc:"筛选字段"`
	Keyword   string    `query:"keyword" maxLength:"100" doc:"搜索关键词"`
	StartTime time.Time `query:"startTime" doc:"筛选起始时间"`
	EndTime   time.Time `query:"endTime" doc:"筛选结束时间"`
}

// AuditOptionListRsp 审计筛选选项响应
type AuditOptionListRsp struct {
	CommonRsp
	Items []string `json:"items" doc:"选项列表"`
}

// SessionOptionListReq 会话筛选选项请求
type SessionOptionListReq struct {
	Field     string    `query:"field" required:"true" enum:"score,model,messageCount,harness" doc:"筛选字段"`
	Keyword   string    `query:"keyword" maxLength:"100" doc:"搜索关键词"`
	StartTime time.Time `query:"startTime" doc:"筛选起始时间"`
	EndTime   time.Time `query:"endTime" doc:"筛选结束时间"`
}

// SessionOptionListRsp 会话筛选选项响应
type SessionOptionListRsp struct {
	CommonRsp
	Items []string `json:"items" doc:"选项列表"`
}
