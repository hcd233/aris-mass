package command

import "github.com/hcd233/aris-mass/internal/common/constant"

const (
	maxRunningTasks  = constant.AgentMaxRunning
	maxEventCount    = constant.AgentMaxEventCount
	maxHistoryCount  = constant.AgentMaxHistoryCount
	maxHistoryBytes  = constant.AgentMaxHistoryBytes
	maxToolNameBytes = 128
	roleUser         = "user"
	roleAssistant    = "assistant"
	phaseStarted     = "started"
	phaseFinished    = "finished"
	phaseFailed      = "failed"
)
