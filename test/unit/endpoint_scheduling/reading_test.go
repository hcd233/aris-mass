package endpoint_scheduling

import (
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

// TestReadingForScopedWindow 带模型后缀的窗口只对模型名包含该后缀的上游模型计入。
func TestReadingForScopedWindow(t *testing.T) {
	t.Parallel()
	snap := vo.QuotaSnapshot{Windows: []vo.QuotaWindow{
		{Key: "five_hour", UsedPercent: 10, ResetsAt: base.Add(time.Hour), WindowMinutes: 300},
		{Key: "seven_day", UsedPercent: 20, ResetsAt: base.Add(48 * time.Hour), WindowMinutes: 10080},
		{Key: "seven_day_sonnet", UsedPercent: 99, ResetsAt: base.Add(48 * time.Hour), WindowMinutes: 10080},
	}}
	if got := snap.ReadingFor("claude-opus-4", base); !got.Known || got.Used != 20 {
		t.Fatalf("opus reading = %+v, want known used 20", got)
	}
	if got := snap.ReadingFor("Claude-Sonnet-4-5", base); got.Used != 99 {
		t.Fatalf("sonnet reading used = %v, want 99", got.Used)
	}
}

// TestReadingForExpiredWindowResets 已过重置时间的窗口视为已重置：用量 0、重置时间按窗口时长顺延。
func TestReadingForExpiredWindowResets(t *testing.T) {
	t.Parallel()
	snap := vo.QuotaSnapshot{Windows: []vo.QuotaWindow{
		{Key: "five_hour", UsedPercent: 100, ResetsAt: base.Add(-time.Hour), WindowMinutes: 300},
	}}
	got := snap.ReadingFor("claude-opus-4", base)
	if got.Used != 0 || !got.Renewals[0].Equal(base.Add(4*time.Hour)) {
		t.Fatalf("reading = %+v, want used 0 renewal %v", got, base.Add(4*time.Hour))
	}
}

// TestReadingForRenewalsBiggestFirst Renewals 按窗口时长从大到小排列；空快照为未知。
func TestReadingForRenewalsBiggestFirst(t *testing.T) {
	t.Parallel()
	snap := vo.QuotaSnapshot{Windows: []vo.QuotaWindow{
		{Key: "primary", UsedPercent: 5, ResetsAt: base.Add(time.Hour), WindowMinutes: 300},
		{Key: "secondary", UsedPercent: 30, ResetsAt: base.Add(72 * time.Hour), WindowMinutes: 10080},
	}}
	got := snap.ReadingFor("gpt-5-codex", base)
	if len(got.Renewals) != 2 || !got.Renewals[0].Equal(base.Add(72*time.Hour)) || got.Used != 30 {
		t.Fatalf("reading = %+v, want secondary first used 30", got)
	}
	if empty := (vo.QuotaSnapshot{}).ReadingFor("x", base); empty.Known {
		t.Fatal("空快照应为未知额度")
	}
}
