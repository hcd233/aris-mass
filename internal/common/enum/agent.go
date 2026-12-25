package enum

const (
	AgentActionHistory = "history"
	AgentActionCreate  = "create"
	AgentActionSend    = "send"
	AgentActionRename  = "rename"
	AgentActionArchive = "archive"
)

const (
	AgentStateQueued      = "queued"
	AgentStateRunning     = "running"
	AgentStateSucceeded   = "succeeded"
	AgentStateFailed      = "failed"
	AgentStateInterrupted = "interrupted"
)

const (
	AgentEventBound   = "bound"
	AgentEventHistory = "history"
	AgentEventUser    = "user"
	AgentEventDelta   = "delta"
	AgentEventTool    = "tool"
	AgentEventPart    = "part"
	AgentEventDone    = "done"
	AgentEventError   = "error"
)

const (
	AgentPartText      = "text"
	AgentPartReasoning = "reasoning"
	AgentPartTool      = "tool"
	AgentOpAppend      = "append"
	AgentOpPut         = "put"
)

const (
	AgentReasonQueueTimeout     = "queue_timeout"
	AgentReasonInterrupted      = "interrupted"
	AgentReasonTargetChanged    = "target_changed"
	AgentReasonBusy             = "busy"
	AgentReasonUnsupported      = "unsupported"
	AgentReasonApprovalRequired = "approval_required"
	AgentReasonNativeError      = "native_error"
	AgentReasonOutputLimit      = "output_limit"
	AgentReasonHistoryChanged   = "history_changed"
)

const (
	AgentHarnessCodex = "codex"
	AgentHarnessPi    = "pi"
)

const (
	AgentStatusReady    = "ready"
	AgentStatusMissing  = "missing"
	AgentStatusDegraded = "degraded"
)
