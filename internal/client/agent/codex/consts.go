package codex

import "time"

const (
	maxEarlyBytes      = 1 << 20
	maxOutputBytes     = 8 << 20
	metadataTimeout    = 20 * time.Second
	interruptTimeout   = 500 * time.Millisecond
	maxCursorPages     = 4096
	turnPageSize       = 16
	modelPageSize      = 100
	requestUnsupported = -32601
	invalidRequest     = -32600
	knownMinor         = 180

	initialize      = "initialize"
	initialized     = "initialized"
	configRead      = "config/read"
	modelList       = "model/list"
	modelRerouted   = "model/rerouted"
	summaryDelta    = "item/reasoning/summaryTextDelta"
	commandDelta    = "item/commandExecution/outputDelta"
	threadList      = "thread/list"
	threadStart     = "thread/start"
	threadRead      = "thread/read"
	threadResume    = "thread/resume"
	threadName      = "thread/name/set"
	threadArchive   = "thread/archive"
	turnsList       = "thread/turns/list"
	turnStart       = "turn/start"
	turnInterrupt   = "turn/interrupt"
	turnCompleted   = "turn/completed"
	itemStarted     = "item/started"
	itemCompleted   = "item/completed"
	agentDelta      = "item/agentMessage/delta"
	agentMessage    = "agentMessage"
	userMessage     = "userMessage"
	full            = "full"
	completed       = "completed"
	inProgress      = "inProgress"
	textType        = "text"
	paginated       = "paginated"
	show            = "show"
	probeThreadID   = "!"
	invalidIDPrefix = "invalid thread id:"
)

const (
	sourceCLI           = "cli"
	sourceVSCode        = "vscode"
	sourceAppServer     = "appServer"
	threadActive        = "active"
	threadIdle          = "idle"
	threadUnloaded      = "notLoaded"
	roleAssistant       = "assistant"
	roleUser            = "user"
	descending          = "desc"
	appServer           = "app-server"
	clientName          = "aris"
	clientVersion       = "1.0.0"
	defaultProvider     = "openai"
	commandApproval     = "item/commandExecution/requestApproval"
	fileApproval        = "item/fileChange/requestApproval"
	permissionApproval  = "item/permissions/requestApproval"
	legacyExecApproval  = "execCommandApproval"
	legacyPatchApproval = "applyPatchApproval"
	declineCancel       = "cancel"
	declineAbort        = "abort"
	unsupported         = "unsupported"
	interrupted         = "interrupted"
)

const (
	reasoning        = "reasoning"
	commandExecution = "commandExecution"
	mcpToolCall      = "mcpToolCall"
	fileChange       = "fileChange"
	dynamicToolCall  = "dynamicToolCall"
	webSearch        = "webSearch"
	collabToolCall   = "collabToolCall"
	imageView        = "imageView"
	toolCallSuffix   = "ToolCall"
	toolStarted      = "started"
	toolFinished     = "finished"
	toolFailed       = "failed"
	inputText        = "inputText"
	effortOrder      = "none minimal low medium high xhigh max"
	jsonNull         = "null"
	succeeded        = "succeeded"
	declined         = "declined"
	canceled         = "canceled"
	changeAdd        = "add"
	changeDelete     = "delete"
	changeUpdate     = "update"
	search           = "search"
	openPage         = "openPage"
	findInPage       = "findInPage"
	maxArgumentDepth = 32
	schemeHTTP       = "http"
	schemeHTTPS      = "https"
)
