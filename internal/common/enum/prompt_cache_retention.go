// Package enum provides common enums for the application.
package enum

// PromptCacheRetention 提示缓存保留策略
type PromptCacheRetention = string

const (

	// PromptCacheRetentionInMemory 内存中保留
	PromptCacheRetentionInMemory PromptCacheRetention = "in_memory"

	// PromptCacheRetention24h 保留24小时
	PromptCacheRetention24h PromptCacheRetention = "24h"
)
