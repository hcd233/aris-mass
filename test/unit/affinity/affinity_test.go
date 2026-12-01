package affinity

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/hcd233/aris-mass/internal/application/llmproxy/usecase"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
)

func TestAffinityKeyPrefersSessionHeader(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), constant.CtxKeyPassthroughHeaders, map[string]string{
		"X-Session-Id": "sess-1",
	})
	key, ok := usecase.AffinityKey(ctx, "gpt-4", "hello")
	fingerprint, _ := usecase.AffinityKey(context.Background(), "gpt-4", "hello")
	if !ok || key == "" || key == fingerprint {
		t.Fatalf("key = %q ok=%v, 应取会话头摘要而非首条消息指纹", key, ok)
	}
}

// TestAffinityKeySessionHeaderDigested 会话头由客户端控制，不得原样拼进 Redis key（长度/字符集不可控）。
func TestAffinityKeySessionHeaderDigested(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 4096) + ":*?"
	ctx := context.WithValue(context.Background(), constant.CtxKeyPassthroughHeaders, map[string]string{
		"X-Session-Id": long,
	})
	key, ok := usecase.AffinityKey(ctx, "gpt-4", "")
	if !ok || len(key) != 16 || strings.Contains(key, "x") {
		t.Fatalf("key = %q (len %d), want 16 位十六进制摘要", key, len(key))
	}
	other, _ := usecase.AffinityKey(context.WithValue(context.Background(), constant.CtxKeyPassthroughHeaders, map[string]string{
		"X-Session-Id": "another",
	}), "gpt-4", "")
	if other == key {
		t.Fatal("不同会话头的摘要应不同")
	}
}

func TestAffinityKeyOpencodeSessionHeader(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), constant.CtxKeyPassthroughHeaders, map[string]string{
		"x-opencode-session": "oc-9",
	})
	key, ok := usecase.AffinityKey(ctx, "gpt-4", "hello")
	same, _ := usecase.AffinityKey(context.WithValue(context.Background(), constant.CtxKeyPassthroughHeaders, map[string]string{
		"X-Opencode-Session": "oc-9",
	}), "gpt-4", "other text")
	if !ok || key != same {
		t.Fatalf("同一会话头应得到同一亲和键（与首条消息无关）: %q vs %q", key, same)
	}
}

func TestAffinityKeyFingerprintStable(t *testing.T) {
	t.Parallel()
	k1, ok1 := usecase.AffinityKey(context.Background(), "gpt-4", "hello")
	k2, ok2 := usecase.AffinityKey(context.Background(), "gpt-4", "hello")
	k3, _ := usecase.AffinityKey(context.Background(), "gpt-4", "other")
	if !ok1 || !ok2 || k1 != k2 {
		t.Fatalf("同输入指纹应稳定: %q %q (ok=%v %v)", k1, k2, ok1, ok2)
	}
	if k1 == k3 {
		t.Fatal("不同输入指纹应不同")
	}
}

func TestAffinityKeyNoInput(t *testing.T) {
	t.Parallel()
	if _, ok := usecase.AffinityKey(context.Background(), "gpt-4", ""); ok {
		t.Fatal("无会话头且无文本应返回 ok=false")
	}
}

func TestAffinityStoreGetPut(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	store := cache.NewEndpointAffinityCache(rdb)
	ctx := context.Background()

	if _, ok := store.Get(ctx, 1, "gpt-4", "k1"); ok {
		t.Fatal("未写入应 miss")
	}
	store.Put(ctx, 1, "gpt-4", "k1", service.AffinityRecord{EndpointID: 42, Worth: 2048}, constant.AffinityHourTTL)
	got, ok := store.Get(ctx, 1, "gpt-4", "k1")
	if !ok || got.EndpointID != 42 || got.Worth != 2048 {
		t.Fatalf("Get = %+v,%v want {42 2048},true", got, ok)
	}
	// 隔离：不同用户/alias/key 不串
	if _, ok := store.Get(ctx, 2, "gpt-4", "k1"); ok {
		t.Fatal("跨用户不应命中")
	}
	if _, ok := store.Get(ctx, 1, "gpt-4", "k2"); ok {
		t.Fatal("不同 key 不应命中")
	}
	// TTL 由写入方给出：1h 缓存的对话 5 分钟后仍在
	mr.FastForward(constant.AffinityTTL + time.Second)
	if _, ok := store.Get(ctx, 1, "gpt-4", "k1"); !ok {
		t.Fatal("1h TTL 的亲和在 5 分钟后应仍命中")
	}
	mr.FastForward(constant.AffinityHourTTL)
	if _, ok := store.Get(ctx, 1, "gpt-4", "k1"); ok {
		t.Fatal("TTL 过期后应 miss")
	}
}

// TestAffinityStoreCorruptValueMisses 值无法解析（含一期遗留的纯端点 ID 格式）时按未命中处理。
func TestAffinityStoreCorruptValueMisses(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	store := cache.NewEndpointAffinityCache(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	for _, v := range []string{"42", "x|1", "42|y"} {
		if err := mr.Set(fmt.Sprintf(constant.AffinityKeyV2Template, 1, "gpt-4", "k1"), v); err != nil {
			t.Fatalf("seed: %v", err)
		}
		if got, ok := store.Get(context.Background(), 1, "gpt-4", "k1"); ok {
			t.Fatalf("value %q: Get = %+v, want miss", v, got)
		}
	}
}

// TestEndpointSinkMarkAndRead 沉底标记可批量读取；Redis 不可用时返回空（fail-open）。
func TestEndpointSinkMarkAndRead(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	sink := cache.NewEndpointSinkCache(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()

	sink.Mark(ctx, 7)
	got := sink.SunkAt(ctx, []uint{7, 8})
	if _, ok := got[7]; !ok || len(got) != 1 {
		t.Fatalf("SunkAt = %v, want only 7", got)
	}
	mr.FastForward(constant.EndpointSinkTTL + time.Second)
	if got := sink.SunkAt(ctx, []uint{7}); len(got) != 0 {
		t.Fatalf("过期后 SunkAt = %v, want empty", got)
	}
	sink.Mark(ctx, 7)
	mr.Close()
	if got := sink.SunkAt(ctx, []uint{7}); len(got) != 0 {
		t.Fatalf("Redis 不可用时 SunkAt = %v, want empty", got)
	}
}
