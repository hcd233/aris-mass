package oauth_credential

import (
	"maps"
	"os"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
)

func TestFullQuotaProbeReconcilesWindows(t *testing.T) {
	t.Parallel()
	legacy, err := os.ReadFile("fixtures/legacy_plus_quota.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range []string{"plus", "pro"} {
		t.Run(plan, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.AutoMigrate(&dbmodel.EndpointOAuthCredential{}); err != nil {
				t.Fatal(err)
			}
			base := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
			credential := dbmodel.EndpointOAuthCredential{EndpointID: 1, Provider: "openai", PlanType: "plus", QuotaUpdatedAt: base}
			if err := db.Create(&credential).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&credential).UpdateColumn("quota_snapshot", string(legacy)).Error; err != nil {
				t.Fatal(err)
			}
			repo := repository.NewOAuthCredentialRepository(db)
			at := func(minute int) time.Time { return base.Add(time.Duration(minute) * time.Minute) }
			primary := vo.QuotaWindow{Key: "primary", UsedPercent: 35, WindowMinutes: 300, ResetsAt: base.Add(4 * time.Hour)}
			secondary := vo.QuotaWindow{Key: "secondary", UsedPercent: 48, WindowMinutes: 10080, ResetsAt: base.Add(6 * 24 * time.Hour)}
			header := func(minute int, w vo.QuotaWindow) {
				t.Helper()
				if err := repo.MergeQuotaWindows(ctx, 1, []vo.QuotaWindow{w}, at(minute)); err != nil {
					t.Fatal(err)
				}
			}
			probe := func(minute int, planType string, windows ...vo.QuotaWindow) {
				t.Helper()
				snapshot := vo.QuotaSnapshot{CapturedAt: at(minute), PlanType: planType, Windows: windows}
				if err := repo.UpdateQuota(ctx, 1, snapshot, at(10)); err != nil {
					t.Fatal(err)
				}
			}
			check := func(minute int, planType string, windows map[string]float64) {
				t.Helper()
				rows, err := repo.ListDisplayByEndpointIDs(ctx, []uint{1})
				if err != nil {
					t.Fatal(err)
				}
				row := rows[1]
				got := map[string]float64{}
				for _, w := range row.Quota.Windows {
					got[w.Key] = w.UsedPercent
				}
				if !maps.Equal(got, windows) || row.Quota.PlanType != planType || row.PlanType != "plus" {
					t.Errorf("quota windows=%v plan=%q credential plan=%q; want %v %q plus", got, row.Quota.PlanType, row.PlanType, windows, planType)
				}
				if !row.Quota.CapturedAt.Equal(at(minute)) || !row.QuotaUpdatedAt.Equal(at(minute)) {
					t.Errorf("captured=%v updated=%v; want %v", row.Quota.CapturedAt, row.QuotaUpdatedAt, at(minute))
				}
			}
			header(-1, primary) // 旧 JSON 没有窗口观测时间，沿用 captured_at。
			check(0, "plus", map[string]float64{"primary": 12})
			probe(1, "plus", primary)
			header(0, secondary) // 完整探测从未见过的窗口也不能被更早的响应插入。
			check(1, "plus", map[string]float64{"primary": 35})
			header(2, secondary)
			newerPrimary := primary
			newerPrimary.UsedPercent = 72
			header(4, newerPrimary)
			probe(3, plan, primary) // 同方案或换方案：删掉缺席的旧 secondary，保留更晚的 primary。
			wantPrimary := map[string]float64{"primary": 72}
			check(4, plan, wantPrimary)
			header(2, secondary)
			header(3, secondary)
			probe(2, "plus", primary, secondary)
			check(4, plan, wantPrimary)
			header(6, secondary)
			probe(5, plan, primary) // secondary 比这次探测还新，即使缺席也应留下。
			check(6, plan, map[string]float64{"primary": 35, "secondary": 48})
			probe(7, plan)
			header(6, primary)
			check(7, plan, map[string]float64{})
		})
	}
}
