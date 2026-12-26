package ui

const noColorEnv = "NO_COLOR"
const noHost = ""

const (
	clientUIColorPrimaryLight = "#C15F3C"
	clientUIColorPrimaryDark  = "#D97757"
	clientUIColorSuccessLight = "#3E7C4F"
	clientUIColorSuccessDark  = "#6FBF73"
	clientUIColorWarningLight = "#B8860B"
	clientUIColorWarningDark  = "#E5C07B"
	clientUIColorErrorLight   = "#B3372F"
	clientUIColorErrorDark    = "#E06C75"
	clientUIColorMutedLight   = "#8A8A8A"
	clientUIColorMutedDark    = "#6E6E6E"

	clientUIIconOK      = "✓"
	clientUIIconFail    = "✗"
	clientUIIconWarn    = "!"
	clientUIIconSection = "◆"

	clientUIProgressUnknown = -1
	clientUIProgressFull    = 100
	clientUIProgressWidth   = 20
)

const (
	errorSeparator         = ": "
	traceIDPrefix          = " traceID="
	commandFailedEN        = "Command failed."
	commandFailedZH        = "命令执行失败。"
	rowGap                 = " "
	rowDetailPrefix        = " · "
	noDetail               = ""
	lineBreak              = "\n"
	stepFormat             = "[%d/%d]"
	panelVerticalPadding   = 0
	panelHorizontalPadding = 1
	existingTTYMode        = 0
	completionBufferSize   = 1
	unknownTotal           = 0
	progressFilled         = "="
	progressRemaining      = "-"
	progressFormat         = "[%s] %3d%% %s"
	renderFailureEN        = "unable to display progress"
	renderFailureZH        = "无法显示进度"
	abortedEN              = "aborted by user"
	abortedZH              = "用户已取消"
	actionFailureEN        = "operation failed unexpectedly"
	actionFailureZH        = "操作意外中止"
	reachableZH            = "连接正常（%s）"
	serverEN               = "server"
	serverZH               = "服务器"
)
