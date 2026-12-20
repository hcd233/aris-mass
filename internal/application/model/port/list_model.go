package port

import (
	"context"
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	commonutil "github.com/hcd233/aris-mass/internal/common/util"
	identityaggregate "github.com/hcd233/aris-mass/internal/domain/identity/aggregate"
	llmagg "github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// ListModelUserView 归属用户只读投影
type ListModelUserView struct {
	ID     uint
	Name   string
	Avatar string
}

// ListModelEndpointView 所属端点只读投影（仅列表展示所需最小字段）
//
// 刻意不含 baseURL / apiKey：平铺列表面向模型编目，不应把上游凭据带进每行。
type ListModelEndpointView struct {
	ID         uint
	Name       string
	Visibility string // private / public
}

// ModelView 是端点分组与平铺列表共用的模型信息。
type ModelView struct {
	ID               uint
	User             *ListModelUserView // 归属用户；用户缺失或已删除时为 nil
	Alias            string
	ModelID          string
	UpstreamModel    string // demo 权限下已脱敏
	Enabled          bool
	Priority         int
	Weight           int
	ContextLength    int
	MaxOutputTokens  int
	Capabilities     []enum.InputModality
	ReasoningEfforts []enum.ReasoningEffort
	Pricing          vo.Pricing
	ConfigMissing    []enum.ConfigMissing // 配置缺失项：pricing（未计价）/spec（未填规格）
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// NewListModelUserView 仅返回展示归属所需的用户字段。
func NewListModelUserView(u *identityaggregate.User) *ListModelUserView {
	if u == nil {
		return nil
	}
	return &ListModelUserView{ID: u.AggregateID(), Name: string(u.Name()), Avatar: string(u.Avatar())}
}

// NewModelView 在构造列表行时统一对 Demo 用户隐藏上游模型名。
func NewModelView(m *llmagg.Model, owner *identityaggregate.User, isDemo bool) ModelView {
	upstreamModel := m.UpstreamModel()
	if isDemo {
		upstreamModel = commonutil.MaskSecret(upstreamModel)
	}
	return ModelView{
		ID:               m.AggregateID(),
		User:             NewListModelUserView(owner),
		Alias:            m.Alias().String(),
		ModelID:          m.ModelID(),
		UpstreamModel:    upstreamModel,
		Enabled:          m.Enabled(),
		Priority:         m.Priority(),
		Weight:           m.Weight(),
		ContextLength:    m.ContextLength(),
		MaxOutputTokens:  m.MaxOutputTokens(),
		Capabilities:     m.Capabilities(),
		ReasoningEfforts: m.ReasoningEfforts(),
		Pricing:          m.Pricing(),
		ConfigMissing:    m.MissingConfig(),
		CreatedAt:        m.CreatedAt(),
		UpdatedAt:        m.UpdatedAt(),
	}
}

// ListModelView 平铺模型列表额外提供端点摘要，未找到端点时留空。
type ListModelView struct {
	ModelView
	Endpoint *ListModelEndpointView
}

// ListModelQuery 平铺模型列表查询命令
//
// ScopeUserID 三态：nil（admin 视角）不过滤；非 nil 精确匹配 user_id。
// Username 仅在 ScopeUserID 为 nil（admin）时生效，按用户名解析出 scope。
type ListModelQuery struct {
	model.CommonParam
	IsDemo        bool
	ScopeUserID   *uint
	Username      string
	Status        string
	EndpointID    uint
	Capability    string
	MissingOnly   bool
	IncludePublic bool // 普通用户视角：并集公开端点下的模型
}

// ListModelHandler 平铺模型列表查询处理器
type ListModelHandler interface {
	Handle(ctx context.Context, q ListModelQuery) ([]*ListModelView, *model.PageInfo, error)
}
