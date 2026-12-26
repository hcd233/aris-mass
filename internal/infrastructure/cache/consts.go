package cache

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

const (
	agentLuaLimits = "local leaseMs, maxRunning, stageSeconds, machineLimit = %d, %d, %d, %d\n"
	agentNoScript  = "NOSCRIPT"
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
	agentReceipt       = "receipt"
	agentFinal         = "final"
	agentPollCheck     = 500 * time.Millisecond
	agentMachineBatch  = 16
	agentMachineFields = 8
	agentPollFields    = 7
	agentEvent         = "event"
	agentPatch         = "patch"
	agentPrune         = "prune"
	agentLimited       = "limited"
	agentReplayBytes   = 8 * 1024 * 1024
	agentReplayCount   = constant.AgentMaxEventRecords
	agentBudgetBytes   = 64 * 1024 * 1024
	agentFallbackTitle = "新会话"
	agentPatchStart    = 8
	agentPatchEnd      = 13
	agentPresent       = "1"
)

const (
	agentTask          = "task"
	agentMachineID     = "machineId"
	agentLatest        = "latest"
	agentSubscribe     = "subscribe"
	agentReadBlock     = 250 * time.Millisecond
	agentReadBatch     = 16
	agentReaderLimit   = 4
	agentReaderCleanup = time.Second
)
