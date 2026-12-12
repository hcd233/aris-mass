package model_call_audit

import (
	"fmt"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
)

// TestRoutingHistorySnapshot 验证事件上限、快照隔离与普通用户序号视图。
func TestRoutingHistorySnapshot(t *testing.T) {
	t.Parallel()
	history := &model.RoutingHistory{}
	for i := range constant.AuditRoutingMaxEvents + 1 {
		history.Add(model.RoutingEvent{
			Endpoint:    fmt.Sprintf("ep-%d", i),
			EndpointSeq: i + 1,
			Action:      enum.RoutingActionRetry,
			DurationMs:  int64(i),
		})
	}
	if got := len(history.Events); got != constant.AuditRoutingMaxEvents {
		t.Fatalf("events = %d, want %d", got, constant.AuditRoutingMaxEvents)
	}
	if history.Omitted != 1 {
		t.Fatalf("omitted = %d, want 1", history.Omitted)
	}

	snapshot := history.Snapshot()
	history.Events[0].Endpoint = "mutated"
	if snapshot.Events[0].Endpoint != "ep-0" {
		t.Fatalf("snapshot 应复制事件，got %q", snapshot.Events[0].Endpoint)
	}

	anonymous := history.Snapshot().WithoutEndpointNames()
	if anonymous.Events[0].Endpoint != "" || anonymous.Events[0].EndpointSeq != 1 {
		t.Fatalf("普通用户视图应保留序号并清空名称: %+v", anonymous.Events[0])
	}
	if history.Events[0].EndpointSeq != 1 {
		t.Fatalf("原始历史不应被修改: %+v", history.Events[0])
	}

	if got := (&model.RoutingHistory{}).Snapshot(); got != nil {
		t.Fatalf("无事件时快照应为 nil, got %+v", got)
	}
	var nilHistory *model.RoutingHistory
	if got := nilHistory.WithoutEndpointNames(); got != nil {
		t.Fatalf("nil 历史应返回 nil, got %+v", got)
	}
}
