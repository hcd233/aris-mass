// Package model_health_probe 验证 404 证据的持久化与主动探测闭环。
package model_health_probe

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/cron"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/aggregate"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
)

func TestProbeClearsRecoveredModelEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "recovered-model") {
			_, _ = w.Write([]byte(`{"choices":[]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"model_not_found"}}`))
	}))
	defer upstream.Close()

	dbName := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:"+dbName+"?mode=memory&cache=shared"),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&dbmodel.Endpoint{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	endpointRepo := repository.NewEndpointRepository(db)
	ep, _ := aggregate.CreateEndpoint(0, "probe-ep", upstream.URL, "", "sk-upstream", true, false, false, false, enum.EndpointAuthAPIKey)
	endpointID, err := endpointRepo.Create(ctx, ep, 1)
	if err != nil {
		t.Fatalf("create endpoint: %v", err)
	}

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	health := cache.NewModelHealthCache(rdb)
	health.Mark(ctx, endpointID, "recovered-model")
	health.Mark(ctx, endpointID, "gone-model")

	stats, err := cron.SweepModelHealthProbe(ctx, health, endpointRepo, upstream.Client())
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if stats.Cleared != 1 || stats.Refreshed != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if health.Unavailable(ctx, endpointID, "recovered-model") {
		t.Fatal("recovered model evidence should be cleared")
	}
	if !health.Unavailable(ctx, endpointID, "gone-model") {
		t.Fatal("missing model evidence should be refreshed")
	}
}
