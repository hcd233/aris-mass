package pi

import "time"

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
	roleAssistant   = "assistant"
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
