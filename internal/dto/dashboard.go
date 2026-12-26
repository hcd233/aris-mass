package dto

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

// DashboardRangeReq dashboard 时间窗 + 时间桶请求
type DashboardRangeReq struct {
	StartTime   time.Time        `query:"startTime" required:"true" doc:"区间起点（RFC3339）"`
	EndTime     time.Time        `query:"endTime" required:"true" doc:"区间终点（RFC3339）"`
	Granularity enum.Granularity `query:"granularity" required:"true" enum:"minute,5minute,10minute,30minute,hour,4hour,day,week" doc:"时间桶粒度"`
}

// DashboardOverviewReq dashboard 总览请求：时间窗 + 图表时间桶粒度 + 可用性状态条桶数
type DashboardOverviewReq struct {
	StartTime     time.Time        `query:"startTime" required:"true" doc:"区间起点（RFC3339）"`
	EndTime       time.Time        `query:"endTime" required:"true" doc:"区间终点（RFC3339）"`
	Granularity   enum.Granularity `query:"granularity" required:"true" enum:"minute,5minute,10minute,30minute,hour,4hour,day,week" doc:"时间桶粒度"`
	UptimeBuckets int              `query:"uptimeBuckets" required:"true" minimum:"1" maximum:"200" doc:"可用性状态条的时间桶数"`
}

// DashboardWindowReq dashboard 时间窗 + 条数请求
type DashboardWindowReq struct {
	StartTime time.Time `query:"startTime" required:"true" doc:"区间起点（RFC3339）"`
	EndTime   time.Time `query:"endTime" required:"true" doc:"区间终点（RFC3339）"`
	Limit     int       `query:"limit" minimum:"1" maximum:"10" default:"5" doc:"返回条数"`
}

// DashboardTopReq dashboard Top 排行请求
type DashboardTopReq struct {
	StartTime time.Time               `query:"startTime" required:"true" doc:"区间起点（RFC3339）"`
	EndTime   time.Time               `query:"endTime" required:"true" doc:"区间终点（RFC3339）"`
	Limit     int                     `query:"limit" minimum:"1" maximum:"10" default:"5" doc:"返回条数"`
	Dimension enum.DashboardDimension `query:"dimension" required:"true" enum:"model,user,apikey,harness" doc:"分组维度（user 仅 admin/demo 可用）"`
	SortBy    enum.DashboardTopSort   `query:"sortBy" enum:"cost,requests,tokens" default:"cost" doc:"排序指标：cost 按费用、requests 按请求数、tokens 按 token 数（均降序）"`
}

// DashboardHeatmapReq dashboard 活跃时段热力图请求
type DashboardHeatmapReq struct {
	StartTime time.Time `query:"startTime" required:"true" doc:"区间起点（RFC3339）"`
	EndTime   time.Time `query:"endTime" required:"true" doc:"区间终点（RFC3339）"`
	TZ        string    `query:"tz" required:"true" minLength:"1" maxLength:"64" doc:"IANA 时区名，如 Asia/Shanghai"`
}

// DashboardFailureItem 某个上游状态码的失败请求数
type DashboardFailureItem struct {
	StatusCode int   `json:"statusCode" doc:"上游状态码：-1 连接异常（建连失败/读流中断/响应解析失败），0 未知错误，其余为 HTTP 状态码"`
	Count      int64 `json:"count" doc:"失败请求数"`
}

// DashboardTokens 成功请求的四维 token（input 为净输入，不含缓存）
type DashboardTokens struct {
	Input      int64 `json:"input" doc:"净输入 token"`
	Output     int64 `json:"output" doc:"输出 token"`
	CacheRead  int64 `json:"cacheRead" doc:"缓存命中 token"`
	CacheWrite int64 `json:"cacheWrite" doc:"缓存写入 token"`
}

// DashboardLatency 首 token 延迟分位数（毫秒；无成功样本时省略）
type DashboardLatency struct {
	P50 *float64 `json:"p50,omitempty" doc:"P50（ms）"`
	P95 *float64 `json:"p95,omitempty" doc:"P95（ms）"`
	P99 *float64 `json:"p99,omitempty" doc:"P99（ms）"`
}

// DashboardStatsItem 统计块
type DashboardStatsItem struct {
	Requests              int64                   `json:"requests" doc:"全部请求数"`
	Success               int64                   `json:"success" doc:"成功请求数（上游 200）"`
	Failures              []*DashboardFailureItem `json:"failures" doc:"失败按上游状态码拆分（请求数降序，合计 = requests − success）；仅周期总量填充，时间序列恒为空"`
	Tokens                *DashboardTokens        `json:"tokens" doc:"token 拆分（仅成功请求）"`
	Cost                  float64                 `json:"cost" doc:"已计价费用（展示单位）"`
	PricedSuccess         int64                   `json:"pricedSuccess" doc:"已计价的成功请求数"`
	Latency               *DashboardLatency       `json:"latency" doc:"首 token 延迟分位数"`
	OutputTokensPerSecond *float64                `json:"outputTokensPerSecond,omitempty" doc:"输出速度 tok/s（仅流式成功请求）"`
	AvgStreamDurationMs   *float64                `json:"avgStreamDurationMs,omitempty" doc:"平均流式时长（ms）"`
}

// DashboardStatsPointItem 时间桶统计
type DashboardStatsPointItem struct {
	Time time.Time `json:"time" doc:"时间桶（UTC）"`
	DashboardStatsItem
}

// DashboardUptimeBucketItem 可用性状态条的一个时间桶
type DashboardUptimeBucketItem struct {
	Start    time.Time               `json:"start" doc:"桶起点"`
	End      time.Time               `json:"end" doc:"桶终点（末桶为区间终点）"`
	Requests int64                   `json:"requests" doc:"请求数"`
	Success  int64                   `json:"success" doc:"成功请求数（上游 200）"`
	Failures []*DashboardFailureItem `json:"failures" doc:"失败按上游状态码拆分（请求数降序，合计 = requests − success）"`
}

// DashboardPeriodItem 一个统计周期
type DashboardPeriodItem struct {
	Summary *DashboardStatsItem        `json:"summary" doc:"周期总量"`
	Series  []*DashboardStatsPointItem `json:"series" doc:"已补齐空桶的时间序列"`
}

// DashboardOverview 本期与上一等长周期
type DashboardOverview struct {
	Currency enum.Currency                `json:"currency" doc:"费用币种"`
	Current  *DashboardPeriodItem         `json:"current" doc:"本期"`
	Previous *DashboardPeriodItem         `json:"previous" doc:"上一等长周期"`
	Uptime   []*DashboardUptimeBucketItem `json:"uptime" doc:"可用性状态条的定长时间桶（无请求的桶为零值）"`
}

// DashboardOverviewRsp dashboard 总览响应
type DashboardOverviewRsp struct {
	CommonRsp
	Data *DashboardOverview `json:"data,omitempty" doc:"总览数据"`
}

// DashboardModelPointItem 模型 × 时间桶用量
type DashboardModelPointItem struct {
	ModelID  string    `json:"modelId" doc:"业务模型ID"`
	Time     time.Time `json:"time" doc:"时间桶（UTC）"`
	Requests int64     `json:"requests" doc:"请求数"`
	Tokens   int64     `json:"tokens" doc:"token 总量（仅成功请求）"`
	Cost     float64   `json:"cost" doc:"已计价费用"`
}

// DashboardModelSeriesRsp 模型序列响应
type DashboardModelSeriesRsp struct {
	CommonRsp
	Data []*DashboardModelPointItem `json:"data" doc:"模型 × 时间桶用量"`
}

// DashboardErrorItem 热门错误
type DashboardErrorItem struct {
	StatusCode int    `json:"statusCode" doc:"上游状态码"`
	Message    string `json:"message" doc:"错误信息（截断到 200 字符）"`
	Count      int64  `json:"count" doc:"出现次数"`
}

// DashboardErrorListRsp 热门错误响应
type DashboardErrorListRsp struct {
	CommonRsp
	Data []*DashboardErrorItem `json:"data" doc:"热门错误"`
}

// DashboardEndpointItem Endpoint 健康度
type DashboardEndpointItem struct {
	Endpoint              string   `json:"endpoint" doc:"Endpoint 名（demo 脱敏）"`
	Requests              int64    `json:"requests" doc:"请求数"`
	ErrorRate             float64  `json:"errorRate" doc:"错误率 0-1"`
	P95LatencyMs          *float64 `json:"p95LatencyMs,omitempty" doc:"首 token P95（ms）"`
	OutputTokensPerSecond *float64 `json:"outputTokensPerSecond,omitempty" doc:"输出速度 tok/s"`
	Cost                  float64  `json:"cost" doc:"已计价费用"`
}

// DashboardEndpointListRsp Endpoint 健康度响应
type DashboardEndpointListRsp struct {
	CommonRsp
	Data []*DashboardEndpointItem `json:"data" doc:"按请求数降序"`
}

// DashboardTopItem Top 排行项
type DashboardTopItem struct {
	Key          string   `json:"key" doc:"分组键"`
	Name         string   `json:"name" doc:"展示名（demo 脱敏）"`
	Requests     int64    `json:"requests" doc:"请求数"`
	Tokens       int64    `json:"tokens" doc:"token 总量（仅成功请求）"`
	CacheHitRate *float64 `json:"cacheHitRate,omitempty" doc:"缓存命中率 0-1"`
	// OutputTokensPerSecond 输出速度（tok/s）：流式成功调用的输出 token 总量 ÷ 流式时长总和；无流式样本时省略
	OutputTokensPerSecond *float64 `json:"outputTokensPerSecond,omitempty" doc:"输出速度 tok/s"`
	Cost                  float64  `json:"cost" doc:"已计价费用"`
	CostShare             float64  `json:"costShare" doc:"费用占比 0-1"`
	RequestShare          float64  `json:"requestShare" doc:"请求数占比 0-1"`
}

// DashboardTop Top 排行
type DashboardTop struct {
	Items         []*DashboardTopItem `json:"items" doc:"前 N 名"`
	OtherRequests int64               `json:"otherRequests" doc:"其余请求合计"`
}

// DashboardTopListRsp Top 排行响应
type DashboardTopListRsp struct {
	CommonRsp
	Data *DashboardTop `json:"data,omitempty" doc:"排行数据"`
}

// DashboardHeatmapCell 热力图格子
type DashboardHeatmapCell struct {
	Weekday int   `json:"weekday" doc:"星期（0=周一 … 6=周日）"`
	Hour    int   `json:"hour" doc:"小时 0-23"`
	Count   int64 `json:"count" doc:"请求数"`
}

// DashboardHeatmapRsp 热力图响应
type DashboardHeatmapRsp struct {
	CommonRsp
	Data []*DashboardHeatmapCell `json:"data" doc:"有数据的格子"`
}

// DashboardHarnessReq 会话结构评测时间窗。
type DashboardHarnessReq struct {
	StartTime time.Time `query:"startTime" required:"true" doc:"起点，含（RFC3339）"`
	EndTime   time.Time `query:"endTime" required:"true" doc:"截止，不含（RFC3339）"`
}

// DashboardHarnessItem 不包含会话标识、消息内容和工具参数。
type DashboardHarnessItem struct {
	Name                 string `json:"name" doc:"会话首轮来源"`
	Sessions             int64  `json:"sessions" doc:"可评测会话数"`
	Segments             int64  `json:"segments" doc:"合并相邻提问后的输入段数"`
	ToolSessions         int64  `json:"toolSessions" doc:"调用过工具的会话数"`
	ToolSegments         int64  `json:"toolSegments" doc:"调用过工具的输入段数"`
	ToolCalls            int64  `json:"toolCalls" doc:"声明的工具调用数"`
	Batches              int64  `json:"batches" doc:"发起工具调用的助手消息数"`
	MultiCallBatches     int64  `json:"multiCallBatches" doc:"声明多次调用的批次数"`
	P50                  int64  `json:"p50" doc:"每段工具调用数中位数"`
	P90                  int64  `json:"p90" doc:"每段工具调用数 P90"`
	ConsecutiveRepeats   int64  `json:"consecutiveRepeats" doc:"连续引用相同工具请求消息的重复次数"`
	CountMismatchBatches int64  `json:"countMismatchBatches" doc:"回传数量不同的批次数"`
	IDMismatchBatches    int64  `json:"idMismatchBatches" doc:"回传等量但编号不匹配的批次数"`
}

// DashboardHarnessData 包含全部有可评测会话的来源，不按审计排行截断。
type DashboardHarnessData struct {
	Items []DashboardHarnessItem `json:"items" doc:"按来源分组的会话统计"`
}

// DashboardHarnessRsp 会话行为评测响应。
type DashboardHarnessRsp struct {
	CommonRsp
	Data DashboardHarnessData `json:"data" doc:"会话统计"`
}

// DashboardCacheSavingsReq 缓存净节省请求：时间窗 + 分组维度
type DashboardCacheSavingsReq struct {
	StartTime time.Time              `query:"startTime" required:"true" doc:"区间起点（RFC3339）"`
	EndTime   time.Time              `query:"endTime" required:"true" doc:"区间终点（RFC3339）"`
	GroupBy   enum.CacheSavingsGroup `query:"groupBy" enum:"model,endpoint" default:"model" doc:"分组维度：model 按业务模型，endpoint 按端点名称快照（同名合并）"`
}

// DashboardCacheSavingsItem 缓存费用汇总（费用与比率仅基于可比样本）
type DashboardCacheSavingsItem struct {
	Key               string   `json:"key" doc:"分组键（模型 ID 或端点名称快照，Demo 端点使用本币种内的行号）"`
	Name              string   `json:"name" doc:"展示名（demo 端点脱敏）"`
	Success           int64    `json:"success" doc:"成功请求数（覆盖率分母）"`
	Comparable        int64    `json:"comparable" doc:"可比样本数"`
	InputCost         float64  `json:"inputCost" doc:"净输入费用（展示单位）"`
	CacheReadCost     float64  `json:"cacheReadCost" doc:"缓存读取费用"`
	CacheWriteCost    float64  `json:"cacheWriteCost" doc:"缓存写入费用"`
	UncachedInputCost float64  `json:"uncachedInputCost" doc:"无缓存输入基准"`
	NetSavings        float64  `json:"netSavings" doc:"净节省 = 基准 − 三项输入费用，允许负值"`
	SavingsRate       *float64 `json:"savingsRate,omitempty" doc:"区间节省率，允许负值，分母为零时省略"`
	CacheHitRate      *float64 `json:"cacheHitRate,omitempty" doc:"可比样本的缓存读取占总输入 Token 的比例；无输入时省略"`
	Coverage          *float64 `json:"coverage,omitempty" doc:"样本覆盖率 0-1；无成功请求时省略"`
}

// DashboardCacheSavingsCurrency 同币种的总计与分组
type DashboardCacheSavingsCurrency struct {
	Currency enum.Currency                `json:"currency" doc:"币种"`
	Total    *DashboardCacheSavingsItem   `json:"total" doc:"总计（聚合全部可比分组）"`
	Groups   []*DashboardCacheSavingsItem `json:"groups" doc:"分组明细（按净节省升序，负值优先）"`
}

// DashboardCacheSavingsRsp 缓存净节省响应
type DashboardCacheSavingsRsp struct {
	CommonRsp
	Data []*DashboardCacheSavingsCurrency `json:"data" doc:"各币种缓存净节省"`
}
