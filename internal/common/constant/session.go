package constant

import "time"

const (
	SessionDetailCacheTTL = 60 * time.Minute
	StoredAssistantPrefix = "a2:"
	SessionHistoryBatch   = 500

	CronModuleSessionTerminalCleanup = "SessionTerminalCleanupCron"

	CronSpecSessionTerminalCleanup = "0 * * * *"

	// BatchDeleteMaxIDs 单次批量删除的 ID 数量上限：删除按 ID 逐条校验归属并执行，
	// 且 ids 走 query 传参受 URL 长度限制，超限时必须显式报错而不是拖到超时。
	BatchDeleteMaxIDs = 200
)
