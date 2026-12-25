package native

import "time"

const (
	maxLine            = 16 << 20
	writeTimeout       = 2 * time.Second
	maxHistoryMessages = 50
	maxHistoryBytes    = 128 * 1024
	maxDeltaBytes      = 32 * 1024
	maxDetailBytes     = 16 << 10
	maxDetailDepth     = 32
	jsonPreview        = "JSON: "
	oscPrefix          = "\x1b]"
	lineWhitespace     = "\n\t"
	redactedText       = "[REDACTED]"
	omittedText        = "[详情过长，已省略]"
	toolStarted        = "started"
	toolFinished       = "finished"
	toolFailed         = "failed"
	roleUser           = "user"
	roleAssistant      = "assistant"
	truncated          = "\n[历史消息过长，已截断]"
)
