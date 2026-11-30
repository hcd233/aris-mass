package aggregate

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/modelcall/vo"
)

// ReconstructAuditInput 从持久层重建聚合的输入参数
type ReconstructAuditInput struct {
	APIKeyID         uint
	ModelID          string
	UpstreamProtocol enum.ProtocolType
	APIProtocol      enum.ProtocolType
	Endpoint         string
	Tokens           vo.TokenBreakdown
	Latency          vo.CallLatency
	Status           vo.CallStatus
	UserAgent        string
	TraceID          string
	CostMicro        *int64
	PricingCurrency  enum.Currency
	CreatedAt        time.Time
}

// ReconstructAudit 从持久层数据重建审计聚合（用于读查询）
func ReconstructAudit(input ReconstructAuditInput) *ModelCallAudit {
	return &ModelCallAudit{
		apiKeyID:         input.APIKeyID,
		modelID:          input.ModelID,
		upstreamProtocol: input.UpstreamProtocol,
		apiProtocol:      input.APIProtocol,
		endpoint:         input.Endpoint,
		tokens:           input.Tokens,
		latency:          input.Latency,
		status:           input.Status,
		userAgent:        input.UserAgent,
		traceID:          input.TraceID,
		costMicro:        input.CostMicro,
		pricingCurrency:  input.PricingCurrency,
		createdAt:        input.CreatedAt,
	}
}
