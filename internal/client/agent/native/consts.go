package native

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

const (
	maxLine            = 16 << 20
	writeTimeout       = 2 * time.Second
	maxHistoryMessages = constant.AgentMaxHistoryCount
	maxHistoryBytes    = constant.AgentMaxHistoryBytes
	maxDeltaBytes      = 32 * 1024
	truncated          = "\n[历史消息过长，已截断]"
)
