package constant

import "time"

const (
	APIKeyPrefix       = "sk-aris-"
	APIKeyCharset      = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	APIKeyRandomLength = 24
	APIKeyMaxCount     = 5

	PeriodManageAPIKey = 1 * time.Minute
	LimitManageAPIKey  = 20

	// APIKeyAuthCacheTTL API Key 鉴权缓存有效期。
	//
	// 吊销前主动覆盖缓存。回源超时必须短于撤权标记的有效期。
	APIKeyAuthCacheTTL = 30 * time.Second
	APIKeyAuthRevoked  = "revoked"
	// APIKeyAuthCacheTTLJitter 鉴权缓存 TTL 的随机抖动上限（实际 TTL = 基准 + [0, jitter)）
	//
	// 没有抖动时，同批写入的条目（进程重启预热、压测同时打同一批 Key）会在同一秒集体
	// 过期，把平滑的回源变成周期尖峰。取基准的 20%，与 cache.ReadCache 的抖动比例一致。
	APIKeyAuthCacheTTLJitter = 6 * time.Second
	// 覆盖一次在途回源即可，普通 API 不必再等待设备离线窗口。
	APIKeyAuthRevocationTTL = APIKeyAuthCacheTTL + APIKeyAuthCacheTTLJitter

	// APIKeyIssueLockTTL 签发 API Key 时按用户串行化的分布式锁 TTL（防并发超额）。
	APIKeyIssueLockTTL = 5 * time.Second
)
