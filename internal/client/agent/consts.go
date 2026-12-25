package agent

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
)

const (
	agentDirName      = "agent"
	deviceFileName    = "device"
	deviceBytes       = 32
	groupOrOtherWrite = 0o022
)

const (
	directoryIDFormat = "%d:%d"
	daemonLockName    = "daemon.lock"
	statusFileName    = "status.json"
	stopPrefix        = "stop-"
	startTimeout      = 10 * time.Second
	statusInterval    = 250 * time.Millisecond
	maxStatusBytes    = 64 << 10
	daemonEnv         = "ARIS_AGENT_CHILD"
	pathEnv           = "PATH"
	startCommand      = "start"
	readyFD           = 3
	controlFD         = 4
	childEnabled      = "1"
	envSeparator      = "="
	digestSeparator   = "\x00"
	handshakeSize     = 1
	firstByte         = 0
	resultBuffer      = 1
)

const (
	emptyField    = ""
	pendingPID    = 0
	fileStart     = 0
	noPermissions = 0
	ignoredMode   = 0
	singleLink    = 1
)

const (
	startErrorEN          = "cannot start the Agent; check the local configuration and file permissions"
	startErrorZH          = "无法启动 Agent，请检查本机配置和文件权限"
	initRequiredEN        = "run aris init to configure this device first"
	initRequiredZH        = "请先运行 aris init 完成配置"
	invalidOriginEN       = "the Agent requires HTTPS or loopback HTTP; run aris init to check the address and API key"
	invalidOriginZH       = "Agent 服务地址须使用 HTTPS 或本机回环 HTTP，请运行 aris init 检查地址和密钥"
	startTimeoutEN        = "Agent startup timed out; check aris agent status"
	startTimeoutZH        = "Agent 启动超时，请检查 aris agent status"
	authErrorEN           = "Agent authentication failed; check account permissions or run aris init again"
	authErrorZH           = "Agent 认证失败，请检查账号权限或重新运行 aris init"
	protocolErrorEN       = "the server rejected Agent v2 registration; check the address and upgrade the server before retrying"
	protocolErrorZH       = "服务端拒绝 Agent v2 注册，请检查服务地址并升级服务端后重试"
	registerErrorEN       = "Agent registration failed; check the service address and network"
	registerErrorZH       = "Agent 注册失败，请检查服务地址和网络"
	configChangedEN       = "startup configuration changed; check aris init settings and try again"
	configChangedZH       = "启动配置已改变，请检查 aris init 配置后重试"
	stoppingEN            = "the Agent is stopping; try again shortly"
	stoppingZH            = "Agent 正在停止，请稍后重试"
	activeConfigChangedEN = "Agent configuration changed; wait for the previous instance to stop and try again"
	activeConfigChangedZH = "Agent 配置已改变，请等待旧进程停止后重试"
)

const (
	filePermissionEN = "unsafe Agent file permissions or ownership"
	filePermissionZH = "Agent 文件权限或归属异常"
	bootUnknownEN    = "cannot verify the active Agent instance"
	bootUnknownZH    = "无法确认当前 Agent 启动批次"
	statusReadEN     = "cannot read Agent status; check local file permissions"
	statusReadZH     = "无法读取 Agent 状态，请检查本机文件权限"
	stopFailedEN     = "cannot stop the Agent; check local file permissions"
	stopFailedZH     = "无法停止 Agent，请检查本机文件权限"
	stopTimeoutEN    = "timed out waiting for the Agent to stop; check aris agent status"
	stopTimeoutZH    = "等待 Agent 停止超时，请检查 aris agent status"
)

const (
	started byte = iota + 1
	alreadyRunning
	authFailed
	registerFailed
	protocolRejected
	configChanged
)

// 设备与私有目录的内部错误上下文，不把底层错误传给启动命令。
const (
	generateDeviceMessage   = "generate device identity"
	openDeviceMessage       = "open device identity"
	inspectDeviceMessage    = "inspect device identity"
	invalidDeviceMessage    = "invalid device identity"
	readDeviceMessage       = "read device identity"
	lockDirectoryMessage    = "lock agent directory"
	invalidClientDirMessage = "invalid client directory"
	createClientDirMessage  = "create client directory"
	unsafeClientDirMessage  = "unsafe client directory"
	createAgentDirMessage   = "create agent directory"
	openAgentDirMessage     = "open agent directory"
	unsafeAgentDirMessage   = "unsafe agent directory"
)

const (
	emptyList         = 0
	firstIndex        = 0
	executableBits    = 0o111
	forbiddenPathByte = 0
	minRevision       = 0
	initialGeneration = 0
	noPendingPoll     = 0
	pollStep          = 1
	firstPart         = 0
	singlePart        = 1
	noSkipped         = 0
	firstItem         = 0
	partIndexOffset   = 1
	modelsFieldBytes  = len(`,"models":[]`)
)

const (
	unassignedSequence  = 0
	sequenceStep        = 1
	eventSeparatorBytes = 1
	verifyPrefixLength  = 1
	indexToCount        = 1
)

const (
	titleIDLength        = 8
	unnamedSessionPrefix = "未命名会话 "
	retryCeiling         = 15 * time.Second
	retryJitterFactor    = 5
	retryMultiplier      = 2
	wakeBuffer           = 1
	noCapacity           = 0
	expiredLease         = 0
	configChangeCode     = "agent configuration changed"
)

const (
	maxRunning    = constant.AgentMaxRunning
	pollRetention = 2 * time.Minute
	leaseMargin   = 5 * time.Second
	flushDelay    = 50 * time.Millisecond
	batchLimit    = constant.AgentMaxEventCount
	outboxLimit   = 1 << 20
	// 每项至少包含序号、类型和分隔符。只预分配指针槽，背压由实际编码字节控制。
	outboxSlots     = outboxLimit / len(`{"seq":1,"type":""},`)
	envelopeReserve = constant.AgentEventReserve
	maxTaskRecords  = 16384
	maxTaskBytes    = 8 << 20
	detailReserve   = 64 << 10
	// 含 120 字符改派名的失败终态单独预留空间。
	terminalReserve = 1024
	backpressure    = 2 * time.Second
	drainTimeout    = 2 * time.Second
)

const (
	privateDirMode  = 0o700
	privateFileMode = 0o600
	logFileName     = "agent.log"
	logBackupName   = logFileName + ".1"
	logMaxBytes     = 5 << 20
	logMaxLine      = 4 << 10
	logVerifyBlock  = 32 << 10
	logQueueSize    = 128
	logMinDupFD     = 3
	logCloseTimeout = 500 * time.Millisecond
	logPollInterval = 200 * time.Millisecond
	logNewline      = '\n'
	logLastByte     = 1
	logStartOffset  = 0
	logNoBits       = 0
)

const (
	logMinTail        = 0
	logMaxTail        = 10_000
	logNoCount        = 0
	logEmpty          = ""
	logAccessMessage  = "cannot access private agent logs"
	logOptionsMessage = "invalid agent log options"
)

const (
	logLevelInvalid = iota
	logLevelInfo
	logLevelWarn
	logLevelError
)

const (
	noWidth          = 0
	wideStatus       = 64
	firstToolCount   = 2
	noNumericColumns = 4
	lastColumnOffset = 1
	dropControl      = -1
	space            = " "
	gap              = "  "
	lineBreak        = "\n"
	separator        = " · "
	panelName        = "Aris Agent"
	pidLabel         = "PID"
	pidFormat        = "%d (%s)"
	codexName        = "Codex"
	piName           = "Pi"
	startHint        = "aris agent start"
	statusHint       = "aris agent status"
	stopHint         = "aris agent stop"
	logsHint         = "aris agent logs"
	warningsHint     = logsHint + " --level warn --tail 20"
)

const (
	noticeTargetEN = "Server: %s"
	noticeTargetZH = "连接地址：%s"
	noticeAccessEN = "Your account can see local Codex and Pi working directories, models and session titles. " +
		"It can start tasks, rename sessions and archive them."
	noticeAccessZH  = "当前账号可以查看本机 Codex、Pi 的工作目录、模型和会话标题，发起任务、改名或归档。"
	noticeContentEN = "While this device is online, your account can read conversations, visible reasoning and tool inputs and outputs. " +
		"The server keeps task content for short-term replay while the device is online."
	noticeContentZH     = "设备在线时可读取对话、公开思考和工具输入输出。任务内容会在服务端保留，供在线时短期回放。"
	noticePermissionsEN = "Tasks use the permissions you granted these tools and may read or modify local files. " +
		"The Agent keeps running after you close the terminal."
	noticePermissionsZH = "任务会使用你已授予工具的权限，可能读取或修改本机文件。关闭终端后仍会在后台运行。"
	stopActionEN        = "To stop"
	stopActionZH        = "停止运行"
	startActionEN       = "To start"
	startActionZH       = "启动"
	statusActionEN      = "Check status"
	statusActionZH      = "查看状态"
	existingEN          = "Showing the existing Agent instance."
	existingZH          = "本机已有实例，当前状态如下。"
	connectedEN         = "Connected"
	connectedZH         = "已连接"
	noToolsEN           = "No supported tools found. The Agent will check again."
	noToolsZH           = "未发现支持的工具，将定期重新检查。"
	syncingToolsEN      = "Syncing %s"
	syncingToolsZH      = "正在同步 %s"
	listSeparatorEN     = ", "
	listSeparatorZH     = "、"
	notRunningEN        = "The Agent is not running. Nothing to stop."
	notRunningZH        = "本机 Agent 未运行，无需停止。"
	stoppedEN           = "Stopped"
	stoppedZH           = "已停止"
	registeringEN       = "Registering"
	registeringZH       = "正在注册"
	runningEN           = "Running"
	runningZH           = "运行中"
	reconnectingEN      = "Reconnecting"
	reconnectingZH      = "正在重连"
)

const (
	connectionEN    = "Connection"
	connectionZH    = "连接"
	heartbeatEN     = "Last heartbeat"
	heartbeatZH     = "最近心跳"
	syncEN          = "Last sync"
	syncZH          = "最近清单同步"
	activeEN        = "Active tasks"
	activeZH        = "活动任务"
	directoryEN     = "Start directory"
	directoryZH     = "启动目录"
	notReportedEN   = "Not reported yet"
	notReportedZH   = "尚未上报"
	toolEN          = "Tool"
	toolZH          = "工具"
	stateEN         = "Status"
	stateZH         = "状态"
	workspacesEN    = "Directories"
	workspacesZH    = "目录"
	sessionsEN      = "Sessions"
	sessionsZH      = "会话"
	skippedEN       = "Skipped"
	skippedZH       = "跳过"
	readyEN         = "Ready"
	readyZH         = "可用"
	missingEN       = "Not found"
	missingZH       = "未发现"
	degradedEN      = "Scan error"
	degradedZH      = "扫描异常"
	syncingEN       = "Syncing"
	syncingZH       = "同步中"
	skippedNoticeEN = "%s skipped %d unreadable records during the scan."
	skippedNoticeZH = "%s 本次扫描跳过 %d 条无法读取的记录。"
	syncNoticeEN    = "Sync error: at least one tool's inventory is out of sync."
	syncNoticeZH    = "清单同步异常：至少一个工具尚未恢复上报。"
	logNoticeEN     = "Log write failed. Some events from this run may be missing."
	logNoticeZH     = "日志写入失败，本次运行的部分事件可能缺失。"
	taskNoticeEN    = "Last task error: %s"
	taskNoticeZH    = "最近任务异常：%s"
	viewLogsEN      = "View logs"
	viewLogsZH      = "查看日志"
)

const (
	infoEN               = "Info"
	infoZH               = "信息"
	warnEN               = "Warning"
	warnZH               = "警告"
	errorEN              = "Error"
	errorZH              = "错误"
	processEN            = "Process"
	processZH            = "进程"
	inventoryEN          = "Inventory"
	inventoryZH          = "清单"
	taskEN               = "Task"
	taskZH               = "任务"
	startedEN            = "Agent starting"
	startedZH            = "Agent 启动中"
	registeredEN         = "Registered and connected"
	registeredZH         = "注册成功，已连接"
	registrationFailedEN = "Registration failed"
	registrationFailedZH = "注册失败"
	disconnectedEN       = "Connection lost, retrying"
	disconnectedZH       = "连接中断，正在重试"
	reconnectedEN        = "Connection restored"
	reconnectedZH        = "连接已恢复"
	countsEN             = "%d directories, %d sessions, %d skipped"
	countsZH             = "目录 %d，会话 %d，跳过 %d"
	skippedCountEN       = "%d skipped"
	skippedCountZH       = "跳过 %d"
	syncFailedEN         = "Sync failed"
	syncFailedZH         = "同步失败"
	syncRecoveredEN      = "Sync restored"
	syncRecoveredZH      = "同步已恢复"
	taskStartedEN        = "Task started"
	taskStartedZH        = "任务开始"
	taskSucceededEN      = "Task completed"
	taskSucceededZH      = "任务完成"
	taskFailedEN         = "Task failed"
	taskFailedZH         = "任务失败"
	changedEN            = "Configuration changed"
	changedZH            = "配置已改变"
	reasonAuthEN         = "authentication failed"
	reasonAuthZH         = "认证失败"
	reasonNetworkEN      = "network error"
	reasonNetworkZH      = "网络异常"
	reasonRejectedEN     = "server rejected the request"
	reasonRejectedZH     = "服务端拒绝请求"
	reasonLocalEN        = "local error"
	reasonLocalZH        = "本机异常"
	reasonQueueEN        = "queue timeout"
	reasonQueueZH        = "排队超时"
	reasonInterruptedEN  = "interrupted"
	reasonInterruptedZH  = "已中断"
	reasonTargetEN       = "target changed"
	reasonTargetZH       = "目标已改变"
	reasonBusyEN         = "target is busy"
	reasonBusyZH         = "目标正忙"
	reasonUnsupportedEN  = "operation not supported"
	reasonUnsupportedZH  = "不支持此操作"
	reasonApprovalEN     = "local approval required"
	reasonApprovalZH     = "需要本机审批"
	reasonNativeEN       = "local tool error"
	reasonNativeZH       = "本机工具异常"
	reasonLimitEN        = "output limit reached"
	reasonLimitZH        = "输出已达上限"
	reasonHistoryEN      = "conversation history changed"
	reasonHistoryZH      = "会话历史已改变"
	unknownReasonEN      = "unknown reason"
	unknownReasonZH      = "原因未知"
)

const (
	autostartFileName      = "autostart"
	serviceLabel           = "top.lvlvko.aris.agent"
	serviceUnitName        = "aris-agent.service"
	darwinAgentsDir        = "Library/LaunchAgents"
	systemdUserDir         = ".config/systemd/user"
	systemdWantsDir        = "default.target.wants"
	plistFileName          = serviceLabel + ".plist"
	serviceThrottleSeconds = 10
	foregroundEnv          = "ARIS_AGENT_FOREGROUND"
	foregroundEnabled      = "1"
	foregroundEnvEntry     = "ARIS_AGENT_FOREGROUND=1"
	launchctlCommand       = "launchctl"
	systemctlCommand       = "systemctl"
	launchctlBootstrap     = "bootstrap"
	launchctlPrint         = "print"
	launchctlKickstart     = "kickstart"
	launchctlLoad          = "load"
	launchctlGUI           = "gui/"
	launchctlForceFlag     = "-w"
	launchctlKillFlag      = "-k"
	systemctlReload        = "daemon-reload"
	unitQuoteFormat        = "%q"
	envPathFormat          = "PATH=%s"
	plistPathSep           = ":"
	launchctlSep           = "/"
	unitWantsTarget        = "../" + serviceUnitName
	systemctlUserFlag      = "--user"
	unitArgSep             = " "
	noSymlinkBits          = 0
)

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>%s</string>
    <string>%s</string>
  </array>
  <key>WorkingDirectory</key><string>%s</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key>
  <dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>%d</integer>
  <key>EnvironmentVariables</key>
  <dict><key>PATH</key><string>%s</string><key>ARIS_AGENT_FOREGROUND</key><string>1</string></dict>
</dict>
</plist>
`

const (
	serviceInstallWarningEN  = "Warning: could not install the auto-start service; the Agent will still run in the background."
	serviceInstallWarningZH  = "警告：无法安装开机自启服务，本次仍在后台运行。"
	serviceActivateWarningEN = "Warning: could not activate the auto-start service; automatic restart will take effect after the next login."
	serviceActivateWarningZH = "警告：无法激活开机自启服务，自动重启将在下次登录后生效。"
	serviceUnitConflictZH    = "无法安装开机自启服务：已存在同名非符号链接文件"
)
