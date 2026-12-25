package command

import "github.com/hcd233/aris-mass/internal/common/constant"

const (
	maxRunningTasks  = constant.AgentMaxRunning
	maxEventCount    = constant.AgentMaxEventCount
	maxHistoryCount  = constant.AgentMaxHistoryCount
	maxHistoryBytes  = constant.AgentMaxHistoryBytes
	maxDetailBytes   = 16 * 1024
	maxToolNameBytes = 128
	roleUser         = "user"
	roleAssistant    = "assistant"
	phaseStarted     = "started"
	phaseFinished    = "finished"
	phaseFailed      = "failed"
)
