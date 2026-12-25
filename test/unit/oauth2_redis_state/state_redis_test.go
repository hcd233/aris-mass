package oauth2_redis_state

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/infrastructure/oauth2"
	"github.com/redis/go-redis/v9"
)

func newManager(t *testing.T) (*oauth2.RedisStateManager, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	return oauth2.NewRedisStateManager(client), server
}

func TestStateConsumedOnce(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	state, err := manager.GenerateState("github")
	if err != nil || !strings.HasPrefix(state, "provider:github:") {
		t.Fatalf("invalid generated state: %v", err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- manager.VerifyState(state) }()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ierr.ErrUnauthorized) {
		t.Fatalf("expected one success and one unauthorized replay, got %v / %v", first, second)
	}
}

func TestStateExpired(t *testing.T) {
	t.Parallel()
	manager, server := newManager(t)
	state, err := manager.GenerateState("google")
	if err != nil {
		t.Fatal(err)
	}
	server.FastForward(10 * time.Minute)
	if err := manager.VerifyState(state); !errors.Is(err, ierr.ErrUnauthorized) {
		t.Fatalf("expired state: got %v, want unauthorized", err)
	}
}

func TestStateStoreUnavailable(t *testing.T) {
	t.Parallel()
	manager, server := newManager(t)
	server.SetError("ERR storage unavailable")
	if _, err := manager.GenerateState("github"); !errors.Is(err, ierr.ErrInternal) {
		t.Fatalf("generate with unavailable storage: %v", err)
	}
	if err := manager.VerifyState("unknown"); !errors.Is(err, ierr.ErrInternal) {
		t.Fatalf("verify with unavailable storage: %v", err)
	}
}
