package agent

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

const (
	agentDirName      = "agent"
	deviceFileName    = "device"
	deviceBytes       = 32
	groupOrOtherWrite = 0o022
)

const (
	directoryIDFormat = "%d:%d"
	daemonLockName    = "daemon.lock"
	statusFileName    = "status.json"
	stopPrefix        = "stop-"
	startTimeout      = 10 * time.Second
	statusInterval    = 250 * time.Millisecond
	maxStatusBytes    = 64 << 10
	daemonEnv         = "ARIS_AGENT_CHILD"
	pathEnv           = "PATH"
	startCommand      = "start"
	readyFD           = 3
	controlFD         = 4
)

const (
	started byte = iota + 1
	alreadyRunning
	authFailed
	registerFailed
	configChanged
)

const (
	titleIDLength        = 8
	unnamedSessionPrefix = "未命名会话 "
	retryCeiling         = 15 * time.Second
	retryJitterFactor    = 5
)

const (
	maxRunning    = constant.AgentMaxRunning
	pollRetention = 2 * time.Minute
	leaseMargin   = 5 * time.Second
	flushDelay    = 50 * time.Millisecond
	batchLimit    = constant.AgentMaxEventCount
	outboxLimit   = 1 << 20
	// 每项至少包含序号、类型和分隔符。只预分配指针槽，背压由实际编码字节控制。
	outboxSlots     = outboxLimit / len(`{"seq":1,"type":""},`)
	envelopeReserve = constant.AgentEventReserve
	backpressure    = 2 * time.Second
	drainTimeout    = 2 * time.Second
)
