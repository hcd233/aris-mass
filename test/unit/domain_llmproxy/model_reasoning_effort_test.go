package domain_llmproxy

import (
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
)

func newReasoningModel(t *testing.T) *aggregate.Model {
	t.Helper()
	m, err := aggregate.CreateModel(1, vo.EndpointAlias("a"), "m", 1, true, 128000, 64000, baseCaps())
	if err != nil {
		t.Fatalf("create model: %v", err)
	}
	return m
}

// 未配置时返回空切片（序列化为 []，而非 null）
func TestModelReasoningEfforts_DefaultEmpty(t *testing.T) {
	t.Parallel()
	m := newReasoningModel(t)
	if got := m.ReasoningEfforts(); got == nil || len(got) != 0 {
		t.Fatalf("default reasoning efforts = %#v, want empty non-nil slice", got)
	}
}

// 乱序 + 重复输入按枚举序（由弱到强）去重保存
func TestModelReasoningEfforts_NormalizesOrderAndDedup(t *testing.T) {
	t.Parallel()
	m := newReasoningModel(t)
	in := []enum.ReasoningEffort{enum.ReasoningEffortMax, enum.ReasoningEffortLow, enum.ReasoningEffortNone, enum.ReasoningEffortLow, enum.ReasoningEffortHigh}
	if err := m.SetReasoningEfforts(in); err != nil {
		t.Fatalf("set reasoning efforts: %v", err)
	}
	want := []enum.ReasoningEffort{enum.ReasoningEffortNone, enum.ReasoningEffortLow, enum.ReasoningEffortHigh, enum.ReasoningEffortMax}
	if got := m.ReasoningEfforts(); !slices.Equal(got, want) {
		t.Fatalf("reasoning efforts = %v, want %v", got, want)
	}
	if err := m.SetReasoningEfforts([]enum.ReasoningEffort{}); err != nil || len(m.ReasoningEfforts()) != 0 {
		t.Fatalf("empty set must clear, got %v err=%v", m.ReasoningEfforts(), err)
	}
}

// 未知档位报错且不改动已有值
func TestModelReasoningEfforts_RejectsUnknown(t *testing.T) {
	t.Parallel()
	m := newReasoningModel(t)
	if err := m.SetReasoningEfforts([]enum.ReasoningEffort{enum.ReasoningEffortHigh}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetReasoningEfforts([]enum.ReasoningEffort{enum.ReasoningEffortLow, "turbo"}); err == nil {
		t.Fatal("unknown reasoning effort must be rejected")
	}
	if got := m.ReasoningEfforts(); !slices.Equal(got, []enum.ReasoningEffort{enum.ReasoningEffortHigh}) {
		t.Fatalf("rejected update must keep previous value, got %v", got)
	}
}
