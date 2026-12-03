package oauth_quota_headers

import (
	"context"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/oauthquota"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

type mergeCall struct {
	endpointID uint
	windows    []vo.QuotaWindow
	observedAt time.Time
}

// chanMerger 把每次合并写入推到通道，测试按接收顺序断言（不靠 sleep 同步）。
type chanMerger struct {
	calls chan mergeCall
}

func (m *chanMerger) MergeQuotaWindows(_ context.Context, endpointID uint, windows []vo.QuotaWindow, at time.Time) error {
	m.calls <- mergeCall{endpointID: endpointID, windows: windows, observedAt: at}
	return nil
}

func receive(t *testing.T, m *chanMerger) mergeCall {
	t.Helper()
	select {
	case c := <-m.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("期望一次额度写库，超时未收到")
		return mergeCall{}
	}
}

// TestRecorderThrottlesSameTier 同账号同分级在节流间隔内只写一次；分级变化（进入用尽）立即写。
func TestRecorderThrottlesSameTier(t *testing.T) {
	t.Parallel()
	m := &chanMerger{calls: make(chan mergeCall, 8)}
	r := oauthquota.NewRecorder(m)
	ctx := t.Context()

	r.Record(ctx, 7, []vo.QuotaWindow{{Key: "five_hour", UsedPercent: 10}}, now)
	if c := receive(t, m); c.endpointID != 7 || c.windows[0].UsedPercent != 10 {
		t.Fatalf("first write = %+v", c)
	}
	r.Record(ctx, 7, []vo.QuotaWindow{{Key: "five_hour", UsedPercent: 20}}, now) // 同分级，被节流
	r.Record(ctx, 7, []vo.QuotaWindow{{Key: "five_hour", UsedPercent: 99}}, now) // 进入用尽，立即写
	if c := receive(t, m); c.windows[0].UsedPercent != 99 {
		t.Fatalf("second write = %+v, want the spent reading (throttled one must not be written)", c)
	}
	r.Record(ctx, 8, []vo.QuotaWindow{{Key: "five_hour", UsedPercent: 20}}, now) // 另一个账号不受影响
	if c := receive(t, m); c.endpointID != 8 {
		t.Fatalf("third write = %+v, want endpoint 8", c)
	}
}

func TestRecorderAdmitsIndependentWindow(t *testing.T) {
	t.Parallel()
	m := &chanMerger{calls: make(chan mergeCall, 4)}
	r := oauthquota.NewRecorder(m)
	r.Record(t.Context(), 9, []vo.QuotaWindow{{Key: "primary", UsedPercent: 5}}, now)
	receive(t, m)
	r.Record(t.Context(), 9, []vo.QuotaWindow{{Key: "secondary", UsedPercent: 10}}, now)
	if c := receive(t, m); c.windows[0].Key != "secondary" || !c.observedAt.Equal(now) {
		t.Fatal(c)
	}
}
