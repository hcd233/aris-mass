package cache

import "time"

const (
	agentDecimal   = 10
	agentIntBits   = 64
	agentStage     = "stage"
	agentPublish   = "publish"
	agentCommitted = "committed"
	agentMachine   = "machine"
	agentPage      = "page"
	agentRegister  = "register"
	agentMissing   = "missing"
	agentInvalid   = "invalid"
	agentDenied    = "denied"
	agentConflict  = "conflict"
	agentTrue      = "true"
)

const (
	agentDuplicate     = "duplicate"
	agentSubmit        = "submit"
	agentPoll          = "poll"
	agentOffline       = "offline"
	agentWait          = "wait"
	agentFinal         = "final"
	agentPollCheck     = 500 * time.Millisecond
	agentMachineFields = 8
	agentPollFields    = 5
)
