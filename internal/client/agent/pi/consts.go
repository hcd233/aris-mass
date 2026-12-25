package pi

import "time"

const (
	emptyField             = ""
	emptyList              = 0
	noBytes                = 0
	firstByte              = 0
	filesystemRoot         = "/"
	versionExpression      = `^\d+\.\d+\.\d+$`
	knownVersionExpression = `^1\.6\.[1-9]\d*$`
	killTimeout            = 2 * abortTimeout
	noPending              = 0
	commandIndex           = 0
	commandPrefix          = "/"
)

const (
	singleLink       = 1
	archiveRootIndex = 0
	archiveDirMode   = 0o700
	ignoredMode      = 0
	noPrefix         = 0
	unsetTimestamp   = 0
	lastReplyOffset  = 1
	userMessageIndex = 0
	userMessageCount = 1
	titleEntryCount  = 1
)

const (
	sessionRootVar  = "PI_CODING_AGENT_SESSION_DIR"
	agentDirVar     = "PI_CODING_AGENT_DIR"
	sessionsDir     = "sessions"
	defaultAgent    = ".pi/agent"
	archiveSuffix   = ".aris-archive"
	jsonl           = ".jsonl"
	versionArg      = "--version"
	modeArg         = "--mode"
	rpcMode         = "rpc"
	sessionArg      = "--session"
	maxVersion      = 64
	maxLine         = 16 << 20
	maxEntries      = 1 << 18
	maxText         = 32 << 20
	maxOutput       = 8 << 20
	responseTimeout = 20 * time.Second
	abortTimeout    = 500 * time.Millisecond
	sessionVersion  = 3
	roleUser        = "user"
	roleSystem      = "system"
	roleAssistant   = "assistant"
	roleToolResult  = "toolResult"
	roleBash        = "bashExecution"
	roleBranch      = "branchSummary"
	roleCompaction  = "compactionSummary"
	textKind        = "text"
	imageKind       = "image"
	thinkingKind    = "thinking"
	callKind        = "toolCall"
	toolStart       = "tool_execution_start"
	toolEnd         = "tool_execution_end"
	finished        = "finished"
	failed          = "failed"
	maxArgDepth     = 32
	redactedText    = "[REDACTED]"
	hiddenField     = "hidden"
	redactedField   = "redacted"
	sessionHeader   = "session"
	sessionInfo     = "session_info"
	sessionMessage  = "message"
	getState        = "get_state"
	getCommands     = "get_commands"
	getModels       = "get_available_models"
	getLevels       = "get_available_thinking_levels"
	setModel        = "set_model"
	setLevel        = "set_thinking_level"
	unknownModels   = "Unknown command: " + getModels
	levelOrder      = "off minimal low medium high xhigh max"
	off             = "off"
	xhigh           = "xhigh"
	maxLevel        = "max"
	setName         = "set_session_name"
	prompt          = "prompt"
	started         = "started"
	abort           = "abort"
	response        = "response"
	messageStart    = "message_start"
	messageUpdate   = "message_update"
	messageEnd      = "message_end"
	textDelta       = "text_delta"
	agentEnd        = "agent_end"
	agentSettled    = "agent_settled"
	retryEnd        = "auto_retry_end"
	interaction     = "extension_ui_request"
	dismissUI       = "extension_ui_response"
	notify          = "notify"
	setStatus       = "setStatus"
	setWidget       = "setWidget"
	setTitle        = "setTitle"
	setEditor       = "set_editor_text"
	stop            = "stop"
	length          = "length"
	toolUse         = "toolUse"
	pending         = "pending"
	deferred        = "deferred"
	stopError       = "error"
	stopAborted     = "aborted"
	nullParent      = "null"
	modelChange     = "model_change"
	thinkingChange  = "thinking_level_change"
	usage           = "usage"
	compaction      = "compaction"
	contextEdit     = "context_edit"
	branchSummary   = "branch_summary"
	custom          = "custom"
	customMessage   = "custom_message"
	label           = "label"
)

const (
	firstPart            = 0
	missingPart          = -1
	singlePart           = 1
	emptyJSONStringBytes = 2
	argumentRoot         = 0
	depthStep            = 1
	changeStep           = 1
	singleArgument       = 1
	jsonObjectStart      = "{"
	jsonArrayStart       = "["
	jsonArrayEnd         = "]"
	objectsPrefix        = `[{`
	stringsPrefix        = `["`
)

const (
	argumentEchoExpression  = `(?i)received\s*arguments\s*:|(?:validation failed|invalid arguments) for tool\b`
	internalFieldExpression = `(?i)^(?:_?meta(?:data)?|internal|details|env(?:ironment)?|config(?:uration)?|` +
		`headers?|image(?:[_-]?url)?|data|blob|binary|base64|.*signature|encrypted[_-]?content|raw[_-]?reasoning|` +
		`moderation|hidden|redacted)$`
)
