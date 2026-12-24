package agent

import "time"

const (
	agentDirName      = "agent"
	deviceFileName    = "device"
	deviceBytes       = 32
	groupOrOtherWrite = 0o022
)

const (
	daemonLockName = "daemon.lock"
	statusFileName = "status.json"
	stopPrefix     = "stop-"
	startTimeout   = 10 * time.Second
	statusInterval = 250 * time.Millisecond
	maxStatusBytes = 64 << 10
	daemonEnv      = "ARIS_AGENT_CHILD"
	pathEnv        = "PATH"
	startCommand   = "start"
	readyFD        = 3
	controlFD      = 4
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
	maxRunning    = 2
	pollRetention = 2 * time.Minute
	leaseMargin   = 5 * time.Second
	flushDelay    = 50 * time.Millisecond
	batchLimit    = 64
	outboxLimit   = 1 << 20
	// 两个规范 UUID 的批次头和无正文的 error 终态各自不到 128 字节。
	envelopeReserve = 128
	backpressure    = 2 * time.Second
	drainTimeout    = 2 * time.Second
)
