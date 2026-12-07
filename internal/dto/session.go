// Package dto Session DTO
package dto

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/common/vo"
)

// SessionSummary Session列表项摘要
type SessionSummary struct {
	ID           uint              `json:"id" doc:"Session ID"`
	CreatedAt    time.Time         `json:"createdAt" doc:"创建时间"`
	UpdatedAt    time.Time         `json:"updatedAt" doc:"更新时间"`
	Summary      string            `json:"summary" doc:"会话总结"`
	Score        *int              `json:"score,omitempty" doc:"人工评分(1-5)"`
	MessageCount int               `json:"messageCount" doc:"消息数量"`
	ToolCount    int               `json:"toolCount" doc:"工具数量"`
	ModelIDs     []string          `json:"modelIds,omitempty" doc:"回答模型ID列表"`
	Metadata     map[string]string `json:"metadata,omitempty" doc:"请求元数据"`
	AgentHarness string            `json:"agentHarness" doc:"来源 Agent Harness（未识别为 Other）"`
	ShareID      string            `json:"shareID" doc:"分享ID（已分享时非空）"`
}

// SessionDetail Session详情
type SessionDetail struct {
	ID           uint              `json:"id" doc:"Session ID"`
	APIKeyName   string            `json:"apiKeyName" doc:"API密钥名称"`
	CreatedAt    time.Time         `json:"createdAt" doc:"创建时间"`
	UpdatedAt    time.Time         `json:"updatedAt" doc:"更新时间"`
	Metadata     map[string]string `json:"metadata,omitempty" doc:"请求元数据"`
	Score        *int              `json:"score,omitempty" doc:"人工评分(1-5)"`
	ScoredAt     *time.Time        `json:"scoredAt,omitempty" doc:"评分时间"`
	Messages     []*MessageItem    `json:"messages" doc:"消息列表"`
	Tools        []*ToolItem       `json:"tools" doc:"工具列表"`
	ShareID      string            `json:"shareID" doc:"分享ID（已分享时非空）"`
	AgentHarness string            `json:"agentHarness" doc:"来源 Agent Harness（未识别为 Other）"`
}

// MessageItem 消息列表项
type MessageItem struct {
	ID           uint               `json:"id" doc:"消息ID"`
	ModelID      string             `json:"modelId" doc:"业务模型ID"`
	Message      *vo.UnifiedMessage `json:"message" doc:"消息内容"`
	CreatedAt    time.Time          `json:"createdAt" doc:"创建时间"`
	MessageIndex *int               `json:"messageIndex,omitempty" doc:"消息在完整会话中的零起始位置（仅私有详情分页）"`
}

// ToolItem 工具列表项
type ToolItem struct {
	ID        uint            `json:"id" doc:"工具ID"`
	Tool      *vo.UnifiedTool `json:"tool" doc:"工具内容"`
	CreatedAt time.Time       `json:"createdAt" doc:"创建时间"`
}

// ListSessionsRsp 分页获取Session列表响应
type ListSessionsRsp struct {
	CommonRsp
	Sessions []*SessionSummary `json:"sessions,omitempty" doc:"Session列表"`
	PageInfo *model.PageInfo   `json:"pageInfo,omitempty" doc:"分页信息"`
}

// ListSessionsByUserReq 分页获取当前用户Session列表请求（JWT认证）
type ListSessionsByUserReq struct {
	model.PageParam
	Sort      enum.Sort `query:"sort" enum:"asc,desc"`
	SortField string    `query:"sortField" maxLength:"50"`
	StartTime time.Time `query:"startTime"`
	EndTime   time.Time `query:"endTime"`
	Keyword   string    `query:"keyword" maxLength:"200" doc:"搜索关键词（在消息内容和推理内容中搜索）"`
	Filter    string    `query:"filter" maxLength:"500" doc:"筛选表达式，格式: field:value"`
}

// GetSessionByUserReq 获取当前用户Session详情请求（JWT认证）
type GetSessionByUserReq struct {
	SessionID uint `query:"id" required:"true" minimum:"1" doc:"Session ID"`
}

// GetSessionRsp 获取Session详情响应
type GetSessionRsp struct {
	CommonRsp
	Session *SessionDetail `json:"session,omitempty" doc:"Session详情"`
}

// SessionMetadata Session 元数据（不含 messages/tools 内容）
type SessionMetadata struct {
	ID           uint              `json:"id" doc:"Session ID"`
	APIKeyName   string            `json:"apiKeyName" doc:"API密钥名称"`
	CreatedAt    time.Time         `json:"createdAt" doc:"创建时间"`
	UpdatedAt    time.Time         `json:"updatedAt" doc:"更新时间"`
	Metadata     map[string]string `json:"metadata,omitempty" doc:"请求元数据"`
	Score        *int              `json:"score,omitempty" doc:"人工评分(1-5)"`
	ScoredAt     *time.Time        `json:"scoredAt,omitempty" doc:"评分时间"`
	MessageCount int               `json:"messageCount" doc:"消息总数"`
	ToolCount    int               `json:"toolCount" doc:"工具总数"`
	ShareID      string            `json:"shareID" doc:"分享ID（已分享时非空）"`
	AgentHarness string            `json:"agentHarness" doc:"来源 Agent Harness（未识别为 Other）"`
	ClientUA     string            `json:"clientUA" doc:"会话创建时的原始 User-Agent（仅详情返回）"`
}

// GetSessionMetadataReq 获取 Session 元数据请求（JWT 认证）
type GetSessionMetadataReq struct {
	SessionID uint `query:"id" required:"true" minimum:"1" doc:"Session ID"`
}

// GetSessionMetadataRsp 获取 Session 元数据响应
type GetSessionMetadataRsp struct {
	CommonRsp
	Session *SessionMetadata `json:"session,omitempty" doc:"Session 元数据"`
}

// GetSessionImageReq 获取会话图片请求
type GetSessionImageReq struct {
	SessionID uint   `query:"id" required:"true" minimum:"1" doc:"Session ID"`
	SHA256    string `query:"sha256" required:"true" pattern:"^[0-9a-f]{64}$" doc:"图片原始字节 SHA256（小写 hex）"`
}

// SessionImage 会话图片读取方式：已上传给 url（短期有效），未上传给 dataUrl
type SessionImage struct {
	URL       string     `json:"url,omitempty" doc:"预签名链接（10 分钟有效）"`
	DataURL   string     `json:"dataUrl,omitempty" doc:"data URL（图片尚未上传对象存储时）"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty" doc:"预签名链接过期时间"`
	Mime      string     `json:"mime" doc:"图片 MIME"`
	Size      int64      `json:"size" doc:"字节数"`
	Width     int        `json:"width" doc:"宽"`
	Height    int        `json:"height" doc:"高"`
}

// GetSessionImageRsp 获取会话图片响应
type GetSessionImageRsp struct {
	CommonRsp
	Image *SessionImage `json:"image,omitempty" doc:"图片读取方式"`
}

// ListSessionQuestionsReq 查询已授权会话的提问目录。
type ListSessionQuestionsReq struct {
	SessionID uint `query:"id" required:"true" minimum:"1" doc:"Session ID"`
}

// SessionQuestionItem 区分同一条去重消息在会话中多次出现的位置。
type SessionQuestionItem struct {
	MessageID    uint   `json:"messageId" doc:"消息 ID"`
	MessageIndex int    `json:"messageIndex" doc:"在完整消息序列中的零起始位置"`
	Preview      string `json:"preview" doc:"至多 100 个字符的纯文本，无文本时为空字符串"`
}

// ListSessionQuestionsRsp 提问目录，不包含消息正文或附件。
type ListSessionQuestionsRsp struct {
	CommonRsp
	Questions []SessionQuestionItem `json:"questions" doc:"按会话顺序排列的提问"`
}

// ListSessionMessagesReq 分页获取 Session 消息请求
type ListSessionMessagesReq struct {
	SessionID uint `query:"id" required:"true" minimum:"1" doc:"Session ID"`
	Page      int  `query:"page" required:"true" minimum:"1" doc:"页码"`
	PageSize  int  `query:"pageSize" required:"true" minimum:"1" maximum:"500" default:"50" doc:"每页条数"`
}

// ListSessionMessagesRsp 分页获取 Session 消息响应
type ListSessionMessagesRsp struct {
	CommonRsp
	Messages []*MessageItem  `json:"messages,omitempty" doc:"消息列表"`
	PageInfo *model.PageInfo `json:"pageInfo,omitempty" doc:"分页信息"`
}

// ListSessionToolsReq 分页获取 Session 工具请求
type ListSessionToolsReq struct {
	SessionID uint   `query:"id" required:"true" minimum:"1" doc:"Session ID"`
	Page      int    `query:"page" required:"true" minimum:"1" doc:"页码"`
	PageSize  int    `query:"pageSize" required:"true" minimum:"1" maximum:"500" default:"20" doc:"每页条数"`
	Query     string `query:"query" maxLength:"100" doc:"按工具名搜索（不区分大小写的子串匹配）"`
}

// ListSessionToolsRsp 分页获取 Session 工具响应
type ListSessionToolsRsp struct {
	CommonRsp
	Tools    []*ToolItem     `json:"tools,omitempty" doc:"工具列表"`
	PageInfo *model.PageInfo `json:"pageInfo,omitempty" doc:"分页信息"`
}

// DeleteSessionReq 删除 Session 请求（支持逗号分隔批量）
type DeleteSessionReq struct {
	IDs string `query:"ids" required:"true" minLength:"1" doc:"Session ID 列表，逗号分隔，如 123 或 123,456,789"`
}

// DeleteSessionRsp 删除响应
type DeleteSessionRsp struct {
	CommonRsp
	DeletedCount int            `json:"deletedCount,omitempty" doc:"成功删除数量"`
	Failures     []DeleteFailed `json:"failures,omitempty" doc:"删除失败列表"`
}

// DeleteFailed 删除失败项
type DeleteFailed struct {
	ID    uint   `json:"id" doc:"Session ID"`
	Error string `json:"error" doc:"失败原因"`
}

// ScoreSessionReq 人工评分请求
type ScoreSessionReq struct {
	Body *ScoreSessionReqBody `json:"body" required:"true" doc:"Request body"`
}

// ScoreSessionReqBody 评分请求体
type ScoreSessionReqBody struct {
	SessionID uint `json:"sessionId" required:"true" minimum:"1" doc:"Session ID"`
	Score     int  `json:"score" required:"true" minimum:"1" maximum:"5" doc:"评分(1-5)"`
}

// ScoreSessionRsp 评分响应
type ScoreSessionRsp struct {
	CommonRsp
	SessionID uint       `json:"sessionId" doc:"Session ID"`
	Score     int        `json:"score" doc:"评分(1-5)"`
	ScoredAt  *time.Time `json:"scoredAt" doc:"评分时间"`
}

// DeleteScoreSessionReq 删除评分请求
type DeleteScoreSessionReq struct {
	SessionID uint `query:"id" required:"true" minimum:"1" doc:"Session ID"`
}
