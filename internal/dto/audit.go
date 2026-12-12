package dto

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
)

// ListAuditLogsReq 审计日志列表请求
type ListAuditLogsReq struct {
	Page      int       `query:"page" required:"true" minimum:"1"`
	PageSize  int       `query:"pageSize" required:"true" minimum:"1" maximum:"500"`
	Query     string    `query:"query" maxLength:"100"`
	Sort      enum.Sort `query:"sort" enum:"asc,desc"`
	SortField string    `query:"sortField" maxLength:"50"`
	StartTime time.Time `query:"startTime"`
	EndTime   time.Time `query:"endTime"`
	Filter    string    `query:"filter" maxLength:"500" doc:"筛选表达式，格式: field:value field2:!value2"`
}

// ListAuditLogsRsp 审计日志列表响应
type ListAuditLogsRsp struct {
	CommonRsp
	Logs     []*AuditLogItem `json:"logs,omitempty" doc:"审计日志列表"`
	PageInfo *model.PageInfo `json:"pageInfo,omitempty" doc:"分页信息"`
}

// AuditLogItem 审计日志条目
type AuditLogItem struct {
	ID                          uint                  `json:"id" doc:"记录ID"`
	CreatedAt                   time.Time             `json:"createdAt" doc:"创建时间"`
	ModelID                     string                `json:"modelId" doc:"业务模型ID"`
	UpstreamProtocol            string                `json:"upstreamProtocol" doc:"上游协议"`
	APIProtocol                 string                `json:"apiProtocol" doc:"接口协议"`
	Endpoint                    string                `json:"endpoint" doc:"调用 Endpoint 名"`
	InputTokens                 int                   `json:"inputTokens" doc:"输入token数"`
	OutputTokens                int                   `json:"outputTokens" doc:"输出token数"`
	CacheCreationInputTokens    int                   `json:"cacheCreationInputTokens" doc:"缓存写入token数"`
	CacheCreation12hInputTokens int                   `json:"cacheCreation12hInputTokens,omitzero" doc:"Responses 12h 缓存写入 token 数"`
	CacheReadInputTokens        int                   `json:"cacheReadInputTokens" doc:"缓存命中token数"`
	FirstTokenLatencyMs         int64                 `json:"firstTokenLatencyMs" doc:"首token延迟(ms)"`
	StreamDurationMs            int64                 `json:"streamDurationMs" doc:"流式持续时间(ms)"`
	UserAgent                   string                `json:"userAgent" doc:"User-Agent"`
	UpstreamStatusCode          int                   `json:"upstreamStatusCode" doc:"上游状态码"`
	ErrorMessage                string                `json:"errorMessage" doc:"错误信息（也可能是触发词命中的标注）"`
	IsError                     bool                  `json:"isError" doc:"是否失败调用（触发词标注不计为失败）"`
	TraceID                     string                `json:"traceId" doc:"Trace ID"`
	Cost                        *float64              `json:"cost,omitempty" doc:"估算费用（展示单位，null=未计价）"`
	InputCost                   *float64              `json:"inputCost,omitempty" doc:"输入费用（展示单位，null=无拆分）"`
	OutputCost                  *float64              `json:"outputCost,omitempty" doc:"输出费用（展示单位，null=无拆分）"`
	CacheCreateCost             *float64              `json:"cacheCreationCost,omitempty" doc:"缓存写入费用（展示单位，null=无拆分）"`
	CacheReadCost               *float64              `json:"cacheReadCost,omitempty" doc:"缓存读取费用（展示单位，null=无拆分）"`
	UncachedInputCost           *float64              `json:"uncachedInputCost,omitempty" doc:"无缓存输入基准（展示单位，null=不可比）"`
	CacheWriteLongCost          *float64              `json:"cacheWriteLongCost,omitempty" doc:"长档缓存写入费用（展示单位，null=无长档）"`
	CacheCostStatus             enum.CacheCostStatus  `json:"cacheCostStatus,omitempty" doc:"缓存费用可信度（comparable/reference/incomplete，空=旧数据）"`
	PricingCurrency             enum.Currency         `json:"pricingCurrency,omitempty" doc:"计价币种"`
	APIKeyName                  string                `json:"apiKeyName" doc:"调用所用 API Key 名称"`
	UserName                    string                `json:"userName" doc:"调用方用户名"`
	UserEmail                   string                `json:"userEmail" doc:"调用方邮箱"`
	Routing                     *model.RoutingHistory `json:"routing,omitempty" doc:"重试与端点切换"`
}
