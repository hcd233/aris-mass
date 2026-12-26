package dashboard_service

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/application/audit/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	commonutil "github.com/hcd233/aris-mass/internal/common/util"
	"github.com/hcd233/aris-mass/internal/domain/modelcall"
)

// TestCacheSavingsSummary 设计稿两条可比样本 + 一条旧成功记录：基准 22,000、净节省 7,300、约 33.18%、覆盖 2/3。
func TestCacheSavingsSummary(t *testing.T) {
	t.Parallel()
	repo := &fakeRepo{savings: []*modelcall.DashboardCacheSavingsRow{
		{Group: "gpt-hit", Currency: "USD", Success: 1, Comparable: 1,
			InputCostMicro: 6_000, CacheReadCostMicro: 1_200, CacheWriteCostMicro: 2_500, UncachedInputCostMicro: 20_000},
		{Group: "gpt-write", Currency: "USD", Success: 1, Comparable: 1,
			CacheWriteCostMicro: 5_000, UncachedInputCostMicro: 2_000},
		{Group: "legacy", Currency: "USD", Success: 1},
	}}
	svc := newService(repo, nil, nil)
	savings, err := svc.CacheSavings(t.Context(), admin, start, end, enum.CacheSavingsGroupModel)
	if err != nil {
		t.Fatalf("CacheSavings: %v", err)
	}
	if len(savings.Currencies) != 1 {
		t.Fatalf("currencies = %+v", savings.Currencies)
	}
	total := savings.Currencies[0].Total
	if total.UncachedInputCostMicro != 22_000 || total.NetSavingsMicro != 7_300 {
		t.Fatalf("totals B/S = %d/%d, want 22000/7300", total.UncachedInputCostMicro, total.NetSavingsMicro)
	}
	if total.SavingsRate == nil || math.Abs(*total.SavingsRate-0.3318) > 0.0001 {
		t.Fatalf("savings rate = %v, want ~0.3318", total.SavingsRate)
	}
	if total.Coverage == nil || math.Abs(*total.Coverage-2.0/3.0) > 1e-9 {
		t.Fatalf("coverage = %v, want 2/3", total.Coverage)
	}
	// 负节省分组排在最前
	if len(savings.Currencies[0].Groups) != 3 || savings.Currencies[0].Groups[0].NetSavingsMicro != -3_000 {
		t.Fatalf("groups must be ordered by net savings: %+v", savings.Currencies[0].Groups)
	}
	if rate := savings.Currencies[0].Groups[0].SavingsRate; rate == nil || *rate != -1.5 {
		t.Fatalf("negative savings rate = %v, want -1.5", rate)
	}
}

func TestDemoEndpointKeysDoNotRevealNames(t *testing.T) {
	t.Parallel()
	repo := &fakeRepo{savings: []*modelcall.DashboardCacheSavingsRow{
		{Group: "same-secret-name", Currency: "USD", Success: 2, Comparable: 1, UncachedInputCostMicro: 300},
		{Group: "same-hidden-name", Currency: "USD", Success: 1, Comparable: 1, UncachedInputCostMicro: 300},
	}}
	svc := newService(repo, nil, nil)
	result, err := svc.CacheSavings(t.Context(), demo, start, end, enum.CacheSavingsGroupEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	dto := port.ToDashboardCacheSavingsDTO(result)
	raw, err := sonic.MarshalString(dto)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "same-secret-name") || strings.Contains(raw, "same-hidden-name") {
		t.Fatalf("原始端点名出现在响应中 %s", raw)
	}
	groups := dto[0].Groups
	if len(groups) != 2 || groups[0].Name != groups[1].Name || groups[0].Key == "" || groups[1].Key == "" || groups[0].Key == groups[1].Key {
		t.Fatalf("脱敏重名的分组必须能区分 %s", raw)
	}
	full, err := svc.CacheSavings(t.Context(), admin, start, end, enum.CacheSavingsGroupEndpoint)
	if err != nil || full.Currencies[0].Groups[0].Key != "same-hidden-name" {
		t.Fatalf("管理员的原始分组键被修改 %v %v", full, err)
	}
	total := result.Currencies[0].Total
	if total.Success != 3 || total.NetSavingsMicro != 600 || total.NetSavingsMicro != full.Currencies[0].Total.NetSavingsMicro {
		t.Fatalf("端点脱敏改变了合计 %v", total)
	}
}

// TestCacheSavingsZeroAndMissing 零基准无比率，无成功样本无覆盖率，币种之间不串。
func TestCacheSavingsZeroAndMissing(t *testing.T) {
	t.Parallel()
	repo := &fakeRepo{savings: []*modelcall.DashboardCacheSavingsRow{
		{Group: "zero", Currency: "USD", Success: 2, Comparable: 2},
		{Group: "unpriced", Currency: "", Success: 3},
	}}
	svc := newService(repo, nil, nil)
	savings, err := svc.CacheSavings(t.Context(), admin, start, end, enum.CacheSavingsGroupModel)
	if err != nil {
		t.Fatal(err)
	}
	if len(savings.Currencies) != 2 {
		t.Fatalf("currencies = %+v", savings.Currencies)
	}
	for _, c := range savings.Currencies {
		if c.Total.SavingsRate != nil {
			t.Errorf("zero baseline must omit rate: %+v", c.Total)
		}
	}
	unpriced := savings.Currencies[0]
	if unpriced.Currency != "" || unpriced.Total.Coverage == nil || *unpriced.Total.Coverage != 0 {
		t.Errorf("no comparable rows must report zero coverage: %+v", unpriced.Total)
	}
}

// TestCacheSavingsScope 权限分流与 demo 端点脱敏。
func TestCacheSavingsScope(t *testing.T) {
	t.Parallel()
	repo := &fakeRepo{savings: []*modelcall.DashboardCacheSavingsRow{
		{Group: "ep-secret", Currency: "USD", Success: 1, Comparable: 1, UncachedInputCostMicro: 100},
	}}
	svc := newService(repo, []uint{3}, nil)

	if _, err := svc.CacheSavings(t.Context(), user, start, end, enum.CacheSavingsGroupEndpoint); err != nil {
		t.Fatalf("user CacheSavings: %v", err)
	}
	calls := repo.callsOf("cache-savings")
	if len(calls) != 1 || len(calls[0].apiKeyIDs) != 1 || calls[0].apiKeyIDs[0] != 3 {
		t.Fatalf("user scope = %+v", calls)
	}

	demoSavings, err := svc.CacheSavings(t.Context(), demo, start, end, enum.CacheSavingsGroupEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	want := commonutil.MaskSecret("ep-secret")
	if got := demoSavings.Currencies[0].Groups[0].Name; got != want {
		t.Fatalf("demo endpoint name = %q, want %q", got, want)
	}
	if got := demoSavings.Currencies[0].Groups[0].Key; got == "ep-secret" || got == "" {
		t.Fatalf("unexpected demo key: %q", got)
	}

	if _, err := svc.CacheSavings(t.Context(), admin, start, end, enum.CacheSavingsGroup("bad")); !errors.Is(err, ierr.ErrValidation) {
		t.Fatalf("invalid group err = %v", err)
	}

	emptyRepo := &fakeRepo{}
	emptySvc := newService(emptyRepo, []uint{}, nil)
	res, err := emptySvc.CacheSavings(t.Context(), user, start, end, enum.CacheSavingsGroupModel)
	if err != nil || len(res.Currencies) != 0 || emptyRepo.callCount() != 0 {
		t.Fatalf("user without keys must short-circuit: %+v %v", res, err)
	}
}
