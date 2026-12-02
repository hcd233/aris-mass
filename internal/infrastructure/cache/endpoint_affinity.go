package cache

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/domain/llmproxy/service"
	"github.com/hcd233/aris-mass/internal/logger"
)

type endpointAffinityCache struct {
	rdb *redis.Client
}

// NewEndpointAffinityCache 构造端点亲和映射（Redis，值为「端点 ID|缓存价值」，TTL 由写入方按缓存寿命给出；读写失败 fail-open）
func NewEndpointAffinityCache(rdb *redis.Client) service.EndpointAffinity {
	return &endpointAffinityCache{rdb: rdb}
}

// Get 读取亲和记录；不存在、Redis 失败或值无法解析时返回 false（fail-open）。
func (c *endpointAffinityCache) Get(ctx context.Context, userID uint, alias, key string) (service.AffinityRecord, bool) {
	val, err := c.rdb.Get(ctx, fmt.Sprintf(constant.AffinityKeyV2Template, userID, alias, key)).Result()
	if err != nil {
		return service.AffinityRecord{}, false
	}
	idPart, worthPart, ok := strings.Cut(val, constant.AffinityValueSeparator)
	if !ok {
		return service.AffinityRecord{}, false
	}
	id, idErr := strconv.ParseUint(idPart, constant.DecimalBase10, 0)
	worth, worthErr := strconv.Atoi(worthPart)
	if idErr != nil || worthErr != nil {
		return service.AffinityRecord{}, false
	}
	return service.AffinityRecord{EndpointID: uint(id), Worth: worth}, true
}

// Put 写入/刷新亲和记录，ttl 为该对话缓存的变冷时间；失败仅告警。
func (c *endpointAffinityCache) Put(ctx context.Context, userID uint, alias, key string, rec service.AffinityRecord, ttl time.Duration) {
	val := fmt.Sprintf(constant.AffinityValueTemplate, rec.EndpointID, rec.Worth)
	if err := c.rdb.Set(ctx, fmt.Sprintf(constant.AffinityKeyV2Template, userID, alias, key), val, ttl).Err(); err != nil {
		logger.WithCtx(ctx).Warn("[EndpointAffinityCache] Put affinity failed", zap.Error(err))
	}
}
