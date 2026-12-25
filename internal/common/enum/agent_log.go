package enum

// 本机守护日志只使用稳定码，显示文案由查看命令决定。
const (
	AgentLogInfo  = "info"
	AgentLogWarn  = "warn"
	AgentLogError = "error"
)

const (
	AgentLogStarted            = "started"
	AgentLogRegistered         = "registered"
	AgentLogRegistrationFailed = "registration_failed"
	AgentLogDisconnected       = "disconnected"
	AgentLogReconnected        = "reconnected"
	AgentLogToolReady          = "tool_ready"
	AgentLogToolMissing        = "tool_missing"
	AgentLogToolDegraded       = "tool_degraded"
	AgentLogSyncFailed         = "sync_failed"
	AgentLogSyncRecovered      = "sync_recovered"
	AgentLogTaskStarted        = "task_started"
	AgentLogTaskSucceeded      = "task_succeeded"
	AgentLogTaskFailed         = "task_failed"
	AgentLogConfigChanged      = "config_changed"
	AgentLogStopped            = "stopped"
)

// 任务失败使用已有的 AgentReason*，不要将服务端文本用作原因。
const (
	AgentLogReasonAuth     = "auth"
	AgentLogReasonNetwork  = "network"
	AgentLogReasonRejected = "rejected"
	AgentLogReasonLocal    = "local"
)
