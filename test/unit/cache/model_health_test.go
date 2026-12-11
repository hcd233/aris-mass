package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
)

func newModelHealthCache(t *testing.T) (*miniredis.Miniredis, service.ModelHealth) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	return mr, cache.NewModelHealthCache(rdb)
}

func TestModelHealthCacheMarkListClear(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, health := newModelHealthCache(t)

	if health.Unavailable(ctx, 7, "upstream-model") {
		t.Fatal("unexpected evidence before Mark")
	}
	health.Mark(ctx, 7, "upstream-model")
	if !health.Unavailable(ctx, 7, "upstream-model") {
		t.Fatal("expected evidence after Mark")
	}

	entries, err := health.List(ctx, 10)
	if err != nil {
		t.Fatalf("List error: %v", err)
	}
	if len(entries) != 1 || entries[0].EndpointID != 7 || entries[0].UpstreamModel != "upstream-model" {
		t.Fatalf("entries = %+v", entries)
	}

	health.Clear(ctx, 7, "upstream-model")
	if health.Unavailable(ctx, 7, "upstream-model") {
		t.Fatal("expected evidence cleared")
	}
}

func TestModelHealthCacheExpires(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mr, health := newModelHealthCache(t)

	health.Mark(ctx, 7, "upstream-model")
	mr.FastForward(time.Hour)
	if health.Unavailable(ctx, 7, "upstream-model") {
		t.Fatal("expected evidence to expire")
	}
}
