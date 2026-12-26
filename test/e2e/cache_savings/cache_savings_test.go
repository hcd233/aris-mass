// Package cache_savings 验证缓存净节省仓储聚合：样本口径、权限隔离、币种隔离与读缓存一致性。
package cache_savings

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/hcd233/aris-mass/internal/application/audit/port"
	"github.com/hcd233/aris-mass/internal/application/audit/query"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/hcd233/aris-mass/test/unit/sqlitetest"
)

func ptr(v int64) *int64      { return &v }
func strPtr(v string) *string { return &v }

func TestCacheSavingsAggregation(t *testing.T) {
	t.Parallel()
	db := sqlitetest.OpenPrivateMemoryDB(t)
	if err := db.AutoMigrate(&dbmodel.ModelCallAudit{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	rows := []*dbmodel.ModelCallAudit{
		{APIKeyID: 1, ModelID: "gpt", Endpoint: "ep-a", CreatedAt: at, UpstreamStatusCode: 200, PricingCurrency: "USD",
			InputTokens: 20, CacheReadInputTokens: 60, CacheCreationInputTokens: 10, OutputTokens: 40,
			InputCostMicro: ptr(6_000), CacheReadCostMicro: ptr(1_200), CacheCreationCostMicro: ptr(2_500),
			UncachedInputCostMicro: ptr(20_000), CacheCostStatus: strPtr("comparable")},
		{APIKeyID: 1, ModelID: "gpt", Endpoint: "ep-a", CreatedAt: at, UpstreamStatusCode: 200, PricingCurrency: "USD",
			CacheCreationInputTokens: 10,
			InputCostMicro:           ptr(0), CacheReadCostMicro: ptr(0), CacheCreationCostMicro: ptr(5_000),
			UncachedInputCostMicro: ptr(2_000), CacheCostStatus: strPtr("comparable")},
		{APIKeyID: 2, ModelID: "gpt", Endpoint: "ep-b", CreatedAt: at, UpstreamStatusCode: 200, PricingCurrency: "USD",
			CacheReadInputTokens: 900},
		{APIKeyID: 2, ModelID: "gpt", Endpoint: "ep-b", CreatedAt: at, UpstreamStatusCode: 500, PricingCurrency: "USD"},
	}
	rows = append(rows, &dbmodel.ModelCallAudit{
		APIKeyID: 1, ModelID: "gpt", Endpoint: "ep-a", CreatedAt: at.Add(3 * time.Hour),
		UpstreamStatusCode: 200, PricingCurrency: "USD",
		InputCostMicro: ptr(0), CacheReadCostMicro: ptr(0), CacheCreationCostMicro: ptr(0),
		UncachedInputCostMicro: ptr(900_000), CacheCostStatus: strPtr("comparable"),
	})
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("create audit: %v", err)
		}
	}
	start, end := at.Add(-time.Hour), at.Add(time.Hour)
	repo := repository.NewDashboardRepository(db, nil)

	grouped, err := repo.QueryCacheSavings(t.Context(), []uint{1}, start, end, enum.CacheSavingsGroupModel)
	if err != nil {
		t.Fatalf("QueryCacheSavings model: %v", err)
	}
	if len(grouped) != 1 {
		t.Fatalf("model groups = %+v", grouped)
	}
	row := grouped[0]
	if row.Group != "gpt" || row.Success != 2 || row.Comparable != 2 || row.UncachedInputCostMicro != 22_000 {
		t.Fatalf("unexpected row: %+v", row)
	}
	if row.InputCostMicro != 6_000 || row.CacheReadCostMicro != 1_200 || row.CacheWriteCostMicro != 7_500 {
		t.Fatalf("unexpected costs: %+v", row)
	}

	// 两条可比调用合计命中 60/100，旧记录、输出和单次百分比均不参与计算。
	svc := query.NewDashboardService(repo, nil, nil, nil)
	admin := port.DashboardScope{Permission: enum.PermissionAdmin}
	savings, err := svc.CacheSavings(t.Context(), admin, start, end, enum.CacheSavingsGroupModel)
	if err != nil {
		t.Fatal(err)
	}
	bucket := port.ToDashboardCacheSavingsDTO(savings)[0]
	if rate := bucket.Groups[0].CacheHitRate; rate == nil || *rate != 0.6 {
		t.Fatalf("model cache hit rate = %v, want 0.6", rate)
	}

	all, err := repo.QueryCacheSavings(t.Context(), nil, start, end, enum.CacheSavingsGroupEndpoint)
	if err != nil {
		t.Fatalf("QueryCacheSavings endpoint: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("endpoint groups = %+v", all)
	}
	byGroup := map[string]*struct{ success, comparable int64 }{}
	for _, r := range all {
		byGroup[r.Group] = &struct{ success, comparable int64 }{r.Success, r.Comparable}
	}
	if g := byGroup["ep-a"]; g == nil || g.success != 2 || g.comparable != 2 {
		t.Fatalf("ep-a = %+v", g)
	}
	if g := byGroup["ep-b"]; g == nil || g.success != 1 || g.comparable != 0 {
		t.Fatalf("ep-b = %+v", g)
	}

	if empty, err := repo.QueryCacheSavings(t.Context(), []uint{}, start, end, enum.CacheSavingsGroupModel); err != nil || len(empty) != 0 {
		t.Fatalf("empty scope = (%+v, %v)", empty, err)
	}

	// 读缓存：同一查询重复执行结果一致（窗口外的 900,000 基准不得混入）
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cachedRepo := repository.NewDashboardRepository(db, cache.NewReadCache(rdb))
	for range 2 {
		cached, err := cachedRepo.QueryCacheSavings(t.Context(), []uint{1}, start, end, enum.CacheSavingsGroupModel)
		if err != nil || len(cached) != 1 || cached[0].UncachedInputCostMicro != 22_000 {
			t.Fatalf("cached query = (%+v, %v)", cached, err)
		}
	}
}
