package agent

import "time"

const (
	agentDirName      = "agent"
	deviceFileName    = "device"
	deviceBytes       = 32
	groupOrOtherWrite = 0o022
)

const (
	titleIDLength        = 8
	unnamedSessionPrefix = "未命名会话 "
	retryCeiling         = 15 * time.Second
	retryJitterFactor    = 5
)
