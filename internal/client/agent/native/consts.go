package native

import "time"

const (
	emptyField            = ""
	executableBits        = 0o111
	noPermissions         = 0
	firstMessage          = 0
	emptyPage             = 0
	noBytes               = 0
	messageSeparatorBytes = 1
	prefixSearchStep      = 1
)

const (
	maxLine            = 16 << 20
	writeTimeout       = 2 * time.Second
	maxHistoryMessages = 50
	maxHistoryBytes    = 128 * 1024
	maxDeltaBytes      = 32 * 1024
	truncated          = "\n[历史消息过长，已截断]"
)
