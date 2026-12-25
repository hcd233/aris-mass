package native

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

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
	maxHistoryMessages = constant.AgentMaxHistoryCount
	maxHistoryBytes    = constant.AgentMaxHistoryBytes
	maxDeltaBytes      = 32 * 1024
	truncated          = "\n[历史消息过长，已截断]"
)
