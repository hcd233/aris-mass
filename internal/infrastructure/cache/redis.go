// Package cache Redis缓存模块
package cache

import (
	"context"
	"fmt"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/config"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/redis/go-redis/v9"
	"github.com/samber/lo"
	"go.uber.org/zap"
)

// CloseCache 关闭Redis客户端连接，用于优雅关闭
func CloseCache(cache *redis.Client) error {
	if cache == nil {
		return nil
	}
	return cache.Close()
}

// InitCache 初始化Redis客户端
func InitCache() *redis.Client {
	cache := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf(constant.HostPortTemplate, config.RedisHost, config.RedisPort),
		Password: config.RedisPassword,
		DB:       constant.RedisDB,
	})

	_ = lo.Must1(cache.Ping(context.Background()).Result())

	logger.Logger().Info("[Cache] Connected to Redis database", zap.String("host", config.RedisHost), zap.String("port", config.RedisPort), zap.Int("db", constant.RedisDB))
	return cache
}
