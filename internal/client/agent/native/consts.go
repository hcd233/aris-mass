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

const (
	emptyList        = 0
	firstByte        = 0
	firstMatch       = 0
	singleBlock      = 1
	detailRoot       = 0
	depthStep        = 1
	nextIndex        = 1
	dropRune         = -1
	detailSeparator  = "\n"
	jsonObjectStart  = "{"
	jsonArrayStart   = "["
	jsonArrayEnd     = "]"
	jsonQuote        = `"`
	singleQuote      = `'`
	redactedJSONText = jsonQuote + redactedText + jsonQuote
	redactedProperty = ":" + redactedJSONText
	percentEscape    = "%"
)

const (
	binaryDetailExpression = `(?i)data:[^,]*;base64,`
	joinedSecretExpression = `(?i)bearer|basic|token|password|api[-_.]?key|key["'\\]*[:=]|-u[^:]*:|` +
		`(?:sk[-_]|gh[pousr]_|github_pat_|xox[baprs]-|AKIA|AIza|eyJ[\w-]+\.)[\w.-]+`
	ansiSequenceExpression = `\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`
	secretKeyExpression    = `(?i)(?:^key$|api[-_ .]?key|access[-_ .]?key|private[-_ .]?key|` +
		`secret|pass(?:word|wd|phrase)|pwd|token|auth(?:orization)?|cookie|signature|credential)`
	secretTextExpression = `(?i)(?:` +
		`(?:api[-_ .]?key|access[-_ .]?key|private[-_ .]?key|secret|pass(?:word|wd|phrase)|pwd|` +
		`token|auth(?:orization)?|cookie|signature|credential|\bkey)["'\\]*\s*[:=]|` +
		// -u 用户名可含空格和转义引号。检查 JSON 原文时，不跨字符串寻找口令分隔符。
		`(?:^|[\s"'])-u(?:[\s"']|$|(?:[^":]|\\")*:)|` +
		`--(?:[\w.-]+[-_.])?(?:api[-_]?key|key|password|passwd|passphrase|token|secret|auth|user)\b|` +
		`\b(?:bearer|basic)(?:\s+|["']\s*,)|\b(?:token|password|api[-_ ]?key)\s+|` +
		`\b(?:sk[-_]|gh[pousr]_|github_pat_|xox[baprs]-|AKIA|AIza|eyJ[\w-]+\.)[\w.-]+|` +
		`-----BEGIN [A-Z ]*PRIVATE KEY-----|://[^/\s]*@)`
	authSchemeExpression     = `(?i)\b(?:bearer|basic)\s*$`
	partIdentifierExpression = `^[a-zA-Z0-9_.-]{1,128}$`
)
