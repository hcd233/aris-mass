package command

const (
	maxRunningTasks  = 2
	maxEventCount    = 64
	maxHistoryCount  = 50
	maxHistoryBytes  = 128 * 1024
	maxDetailBytes   = 16 * 1024
	maxToolNameBytes = 128
	roleUser         = "user"
	roleAssistant    = "assistant"
	phaseStarted     = "started"
	phaseFinished    = "finished"
	phaseFailed      = "failed"
)
