package cache

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/logger"
)

type endpointSinkCache struct {
	rdb *redis.Client
}

// NewEndpointSinkCache 构造订阅端点沉底标记（Redis，跨 Pod 共享，TTL 见 constant.EndpointSinkTTL；读写失败 fail-open）
func NewEndpointSinkCache(rdb *redis.Client) service.EndpointSink {
	return &endpointSinkCache{rdb: rdb}
}

// Mark 记录端点刚被上游限流（值为 Unix 毫秒）；失败仅告警。
func (c *endpointSinkCache) Mark(ctx context.Context, endpointID uint) {
	key := fmt.Sprintf(constant.EndpointSinkKeyTemplate, endpointID)
	if err := c.rdb.Set(ctx, key, time.Now().UnixMilli(), constant.EndpointSinkTTL).Err(); err != nil {
		logger.WithCtx(ctx).Warn("[EndpointSinkCache] Mark sunk failed", zap.Uint("endpointID", endpointID), zap.Error(err))
	}
}

// SunkAt 一次 MGET 批量读取沉底时间；未沉底、值非法或 Redis 失败的端点不出现在返回值中。
func (c *endpointSinkCache) SunkAt(ctx context.Context, endpointIDs []uint) map[uint]time.Time {
	out := make(map[uint]time.Time, len(endpointIDs))
	if len(endpointIDs) == 0 {
		return out
	}
	keys := make([]string, len(endpointIDs))
	for i, id := range endpointIDs {
		keys[i] = fmt.Sprintf(constant.EndpointSinkKeyTemplate, id)
	}
	vals, err := c.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return out
	}
	for i, v := range vals {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if ms, parseErr := strconv.ParseInt(s, constant.DecimalBase10, constant.BitSize64); parseErr == nil {
			out[endpointIDs[i]] = time.UnixMilli(ms)
		}
	}
	return out
}
