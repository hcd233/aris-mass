package dashboard_handler

import (
	"context"
	"testing"
	"time"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/application/audit/port"
	"github.com/hcd233/aris-mass/internal/domain/modelcall"
	"github.com/hcd233/aris-mass/internal/dto"
)

func (f *fakeDashboard) HarnessEvaluation(
	_ context.Context,
	s port.DashboardScope,
	from, to time.Time,
) ([]*modelcall.DashboardHarnessRow, error) {
	f.scope = s
	if from != start || to != end {
		return nil, nil
	}
	return []*modelcall.DashboardHarnessRow{{
		Name: "Pi", Sessions: 2, Segments: 3, ToolSessions: 1, ToolSegments: 2,
		ToolCalls: 7, Batches: 4, MultiCallBatches: 1, P50: 2, P90: 5,
		ConsecutiveRepeats: 1, CountMismatchBatches: 1, IDMismatchBatches: 2,
	}}, nil
}

func TestDashboardHarnessResponse(t *testing.T) {
	t.Parallel()
	f := &fakeDashboard{}
	rsp, err := newHandler(f).HandleDashboardHarness(adminCtx(t), &dto.DashboardHarnessReq{StartTime: start, EndTime: end})
	if err != nil || f.scope.UserID != 7 {
		t.Fatalf("scope = %+v, err = %v", f.scope, err)
	}
	body, err := sonic.Marshal(rsp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(body, &got); err != nil || len(got.Data.Items) != 1 {
		t.Fatalf("bad wire response: %s, %v", body, err)
	}
	item := got.Data.Items[0]
	if item["name"] != "Pi" || item["idMismatchBatches"] != float64(2) || item["p90"] != float64(5) || len(item) != 13 {
		t.Fatalf("unexpected fields: %s", body)
	}
}
