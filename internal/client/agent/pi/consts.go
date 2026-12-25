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
	replySeparator   = "-"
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
	sessionHeader   = "session"
	sessionInfo     = "session_info"
	sessionMessage  = "message"
	getState        = "get_state"
	getCommands     = "get_commands"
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
