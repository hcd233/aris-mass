package model

import (
	"slices"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

// RoutingEvent 记录一次失败以及实际执行的重试或端点切换。
type RoutingEvent struct {
	Endpoint        string              `json:"endpoint,omitempty" doc:"失败的端点名称"`
	EndpointSeq     int                 `json:"endpointSeq,omitzero" doc:"本次请求内的端点序号"`
	NextEndpoint    string              `json:"nextEndpoint,omitempty" doc:"切换后的端点名称"`
	NextEndpointSeq int                 `json:"nextEndpointSeq,omitzero" doc:"切换后端点序号"`
	Action          enum.RoutingAction  `json:"action" doc:"后续动作：同端点重试或切换端点"`
	Reason          enum.RoutingFailure `json:"reason" doc:"失败分类"`
	StatusCode      int                 `json:"statusCode,omitzero" doc:"收到的上游 HTTP 状态码"`
	DurationMs      int64               `json:"durationMs" doc:"重试前的请求耗时，或切换前在该端点的累计耗时"`
	BackoffMs       int64               `json:"backoffMs,omitzero" doc:"同端点重试的退避时间"`
}

// RoutingHistory 保存一次调用的失败处理过程。终局由同一条审计记录的结果字段表示。
type RoutingHistory struct {
	Events  []RoutingEvent `json:"events" doc:"按发生顺序记录的重试或切换"`
	Omitted int            `json:"omitted,omitzero" doc:"超出保留上限的事件数量"`
}

func (h *RoutingHistory) Add(event RoutingEvent) {
	if len(h.Events) >= constant.AuditRoutingMaxEvents {
		h.Omitted++
		return
	}
	h.Events = append(h.Events, event)
}

// Snapshot 为异步审计复制事件，未发生重试或切换时返回 nil。
func (h *RoutingHistory) Snapshot() *RoutingHistory {
	if h == nil || len(h.Events) == 0 {
		return nil
	}
	return &RoutingHistory{Events: slices.Clone(h.Events), Omitted: h.Omitted}
}

// WithoutEndpointNames 返回仅保留端点序号的副本，供普通用户展示。
//
// 旧记录没有序号时端点名同样被清空，前端按匿名端点展示。
func (h *RoutingHistory) WithoutEndpointNames() *RoutingHistory {
	snap := h.Snapshot()
	if snap == nil {
		return nil
	}
	for i := range snap.Events {
		snap.Events[i].Endpoint = ""
		snap.Events[i].NextEndpoint = ""
	}
	return snap
}
