package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/logger"
)

type modelHealthCache struct {
	rdb *redis.Client
}

// NewModelHealthCache 构造模型不可用证据缓存（Redis，跨 Pod 共享，TTL 见 constant.ModelHealthTTL）。
func NewModelHealthCache(rdb *redis.Client) service.ModelHealth {
	return &modelHealthCache{rdb: rdb}
}

// Unavailable 读取证据；Redis 失败按无证据处理（fail-open）。
func (c *modelHealthCache) Unavailable(ctx context.Context, endpointID uint, upstreamModel string) bool {
	exists, err := c.rdb.Exists(ctx, modelHealthKey(endpointID, upstreamModel)).Result()
	if err != nil {
		return false
	}
	return exists > 0
}

// Mark 写入/刷新证据，值为上游模型名，供主动探测使用。
func (c *modelHealthCache) Mark(ctx context.Context, endpointID uint, upstreamModel string) {
	if err := c.rdb.Set(ctx, modelHealthKey(endpointID, upstreamModel), upstreamModel, constant.ModelHealthTTL).Err(); err != nil {
		logger.WithCtx(ctx).Warn("[ModelHealthCache] Mark failed", zap.Uint("endpointID", endpointID), zap.Error(err))
	}
}

// Clear 删除证据。
func (c *modelHealthCache) Clear(ctx context.Context, endpointID uint, upstreamModel string) {
	if err := c.rdb.Del(ctx, modelHealthKey(endpointID, upstreamModel)).Err(); err != nil {
		logger.WithCtx(ctx).Warn("[ModelHealthCache] Clear failed", zap.Uint("endpointID", endpointID), zap.Error(err))
	}
}

// List 扫描证据（SCAN），最多返回 limit 条；Redis 失败返回空。
func (c *modelHealthCache) List(ctx context.Context, limit int) ([]service.ModelHealthEntry, error) {
	if limit <= 0 {
		return nil, nil
	}
	entries := make([]service.ModelHealthEntry, 0, limit)
	cursor := uint64(0)
	for {
		keys, next, err := c.rdb.Scan(ctx, cursor, constant.ModelHealthScanMatch, int64(limit)).Result()
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			endpointID, ok := parseModelHealthKey(key)
			if !ok {
				continue
			}
			model, err := c.rdb.Get(ctx, key).Result()
			if err != nil || model == "" {
				continue
			}
			entries = append(entries, service.ModelHealthEntry{EndpointID: endpointID, UpstreamModel: model})
			if len(entries) >= limit {
				return entries, nil
			}
		}
		cursor = next
		if cursor == 0 {
			return entries, nil
		}
	}
}

func modelHealthKey(endpointID uint, upstreamModel string) string {
	sum := sha256.Sum256([]byte(upstreamModel))
	digest := hex.EncodeToString(sum[:])[:constant.ModelHealthKeyDigestLength]
	return fmt.Sprintf(constant.ModelHealthKeyTemplate, endpointID, digest)
}

func parseModelHealthKey(key string) (uint, bool) {
	rest, ok := strings.CutPrefix(key, constant.ModelHealthKeyPrefix)
	if !ok {
		return 0, false
	}
	idPart, _, ok := strings.Cut(rest, ":")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseUint(idPart, constant.DecimalBase10, 0)
	if err != nil {
		return 0, false
	}
	return uint(id), true
}
