package command

const (
	uuidLength        = 36
	randomUUIDVersion = 4
	digestLength      = 64
	maxTextBytes      = 64 * 1024
	maxTitleRunes     = 120
	maxRunningTasks   = 2
	pathSeparators    = "/\\:"
	maxEventCount     = 64
	maxHistoryCount   = 50
	maxHistoryBytes   = 128 * 1024
	maxToolNameBytes  = 128
	roleUser          = "user"
	roleAssistant     = "assistant"
	phaseStarted      = "started"
	phaseFinished     = "finished"
	phaseFailed       = "failed"
)
