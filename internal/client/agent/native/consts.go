package native

import "time"

const (
	maxLine            = 16 << 20
	writeTimeout       = 2 * time.Second
	maxHistoryMessages = 50
	maxHistoryBytes    = 128 * 1024
	maxDeltaBytes      = 32 * 1024
	truncated          = "\n[历史消息过长，已截断]"
)
