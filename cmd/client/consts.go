package main

const (
	commandIndex       = 0
	firstArgument      = 1
	failureExitCode    = 1
	versionTemplate    = "{{.Version}}\n"
	initCommand        = "init"
	statusCommand      = "status"
	modelCommand       = "model"
	exportCommand      = "export"
	helpCommand        = "help"
	completionCommand  = "completion"
	hostFlag           = "host"
	jsonFlag           = "json"
	noDescriptionsFlag = "no-descriptions"
	defaultHost        = ""
	commandSeparator   = " "
	noArguments        = 0
	completionDebugEnv = "BASH_COMP_DEBUG_FILE"
	existingFileMode   = 0
)

const (
	agentCommand   = "agent"
	startCommand   = "start"
	restartCommand = "restart"
	stopCommand    = "stop"
	logsCommand    = "logs"
	tailFlag       = "tail"
	tailShort      = "n"
	levelFlag      = "level"
	followFlag     = "follow"
	followShort    = "f"
	unsetLogOption = ""
	defaultLogTail = 50
	logResultSize  = 1
)

const (
	agentShortEN     = "Manage the local Agent"
	agentShortZH     = "管理本机 Agent"
	agentStartEN     = "Start the Agent in the background and connect to this account"
	agentStartZH     = "启动后台 Agent 并连接当前账号"
	agentRestartEN   = "Restart with the installed version after active tasks finish, or start if stopped"
	agentRestartZH   = "等待当前任务结束后用已安装版本重启，未运行时启动"
	agentStatusEN    = "Show the local Agent, connection and sync status"
	agentStatusZH    = "查看本机 Agent 的运行、连接和同步状态"
	agentStopEN      = "Stop the local Agent and interrupt its tasks"
	agentStopZH      = "中止本机 Agent 的任务并下线"
	agentDirectoryEN = "Cannot read the working directory. Change directories and try again."
	agentDirectoryZH = "无法读取启动目录，请切换目录后重试。"
	agentLogsEN      = "Read local Agent logs, even when the Agent is stopped"
	agentLogsZH      = "查看本机 Agent 日志，停止后仍可离线查看"
	tailUsageEN      = "Show the last `N` matching entries (0–10000, default 50)"
	tailUsageZH      = "显示过滤后最近 `N` 条记录（0 到 10000，默认 50）"
	levelUsageEN     = "Minimum `level`: info (default), warn or error"
	levelUsageZH     = "最低`级别`：info（默认）、warn 或 error"
	followUsageEN    = "Follow new entries; use -n 0 for new entries only. Ctrl+C to exit"
	followUsageZH    = "持续查看新记录；配合 -n 0 只看新增，按 Ctrl+C 退出"
	logJSONUsageEN   = "Write one JSON object per line (JSONL)"
	logJSONUsageZH   = "每行输出一个 JSON 对象（JSONL）"
)

const (
	logOptionsEN = "Use --tail with an integer from 0 to 10000 and --level with info, warn or error."
	logOptionsZH = "--tail 须为 0 到 10000 的整数，--level 须为 info、warn 或 error。"
	logAccessEN  = "Cannot read Agent logs. Check HOME, file permissions and ownership; symbolic links are not allowed."
	logAccessZH  = "无法读取 Agent 日志。请检查 HOME、文件权限和归属，日志目录或文件不能是符号链接。"
	logInvalidEN = "Skipped invalid Agent log entries."
	logInvalidZH = "已跳过损坏的 Agent 日志记录。"
	logOutputEN  = "Cannot output Agent logs. Check the output destination."
	logOutputZH  = "无法输出 Agent 日志，请检查输出目标。"
	logEmptyEN   = "No matching Agent log entries."
	logEmptyZH   = "暂无匹配的 Agent 日志。"
)

const (
	stdoutWriteOp     = "write"
	statusJSONFailure = "Command failed."
)

const (
	rootShortEN    = "Aris client"
	rootShortZH    = "Aris 客户端"
	initShortEN    = "Initialize aris client (host + API key)"
	initShortZH    = "初始化 Aris 客户端（服务器地址和 API 密钥）"
	hostUsageEN    = "Aris server origin, e.g. https://aris.example.com"
	hostUsageZH    = "Aris `服务器地址`，例如 https://aris.example.com"
	statusShortEN  = "Show aris client status"
	statusShortZH  = "查看 Aris 客户端状态"
	jsonUsageEN    = "Output machine-readable JSON"
	jsonUsageZH    = "输出机器可读的 JSON"
	modelShortEN   = "Manage local agent model configuration"
	modelShortZH   = "管理本机 Agent 的模型配置"
	exportTargets  = " (opencode/pi/codex/claude-code/dsh/qoder/minimax-code)"
	exportShortEN  = "Export aris models to a local agent harness" + exportTargets
	exportShortZH  = "将 Aris 模型导出到本机 Agent 工具" + exportTargets
	updateShortEN  = "Update aris to the latest release"
	updateShortZH  = "将 aris 更新到最新版本"
	versionShortEN = "Print the aris client version"
	versionShortZH = "显示 Aris 客户端版本"
)

const (
	helpUsageEN       = "Show help for %s"
	helpUsageZH       = "显示帮助：%s"
	versionUsageEN    = "Show version for aris"
	versionUsageZH    = "显示 aris 版本"
	helpShortEN       = "Help about any command"
	helpShortZH       = "查看指定命令的帮助"
	completionShortEN = "Generate the autocompletion script for the specified shell"
	completionShortZH = "为指定 Shell 生成自动补全脚本"
	shellCompletionEN = "Generate the autocompletion script for %s"
	shellCompletionZH = "为 %s 生成自动补全脚本"
	noDescriptionsEN  = "Disable completion descriptions"
	noDescriptionsZH  = "禁用补全说明"
	unknownCommandEN  = "Unknown command. Run `%s --help` to see available commands."
	unknownCommandZH  = "未知命令。运行 `%s --help` 查看可用命令。"
	invalidArgsEN     = "Invalid arguments. Run `%s --help` for usage."
	invalidArgsZH     = "参数无效。运行 `%s --help` 查看用法。"
	invalidFlagEN     = "Invalid flag or flag value. Run `%s --help` for usage."
	invalidFlagZH     = "选项或选项值无效。运行 `%s --help` 查看用法。"
)

const (
	bashShell         = "bash"
	zshShell          = "zsh"
	fishShell         = "fish"
	powerShell        = "powershell"
	completionGuideZH = "为指定 Shell 生成 aris 自动补全脚本。运行 aris completion [Shell] --help 查看加载和安装方法。"
	bashGuideZH       = `为 Bash 生成 aris 自动补全脚本。

此脚本依赖 bash-completion。若未安装，请先使用系统包管理器安装并启用它。

在当前会话中加载：

    source <(aris completion bash)

要在每次启动时自动加载，请按系统执行一次以下命令，然后打开新的 Bash 会话。

Linux（需要目标目录的写入权限）：

    aris completion bash > /etc/bash_completion.d/aris

macOS（使用 Homebrew）：

    aris completion bash > "$(brew --prefix)/etc/bash_completion.d/aris"`
	zshGuideZH = `为 Zsh 生成 aris 自动补全脚本。

若尚未启用补全，请先运行一次以下命令并重新打开 Zsh：

    echo 'autoload -U compinit; compinit' >> ~/.zshrc

在当前会话中加载：

    source <(aris completion zsh)

要在每次启动时自动加载，请按系统执行一次以下命令，然后打开新的 Zsh 会话。

Linux（需要目标目录的写入权限）：

    aris completion zsh > "${fpath[1]}/_aris"

macOS（使用 Homebrew）：

    aris completion zsh > "$(brew --prefix)/share/zsh/site-functions/_aris"`
	fishGuideZH = `为 fish 生成 aris 自动补全脚本。

在当前会话中加载：

    aris completion fish | source

要在每次启动时自动加载，请执行一次以下命令，然后打开新的 fish 会话：

    mkdir -p ~/.config/fish/completions
    aris completion fish > ~/.config/fish/completions/aris.fish`
	powerShellGuideZH = `为 PowerShell 生成 aris 自动补全脚本。

在当前会话中加载：

    aris completion powershell | Out-String | Invoke-Expression

要在每次启动时自动加载，请将加载命令追加到 PowerShell 配置文件，然后打开新的会话：

    if (-not (Test-Path $PROFILE)) { New-Item -ItemType File -Force -Path $PROFILE | Out-Null }
    Add-Content -Path $PROFILE -Value 'aris completion powershell | Out-String | Invoke-Expression'`
)

const (
	usageEN = `Usage:
  {{.CommandPath}}{{if .HasAvailableSubCommands}} [command]{{else}} [flags]{{end}}{{if .HasAvailableSubCommands}}

Available Commands:{{range .Commands}}{{if or .IsAvailableCommand (eq .Name "help")}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

Use "{{.CommandPath}} [command] --help" for more information about a command.{{end}}
`
	usageZH = `用法：
  {{.CommandPath}}{{if .HasAvailableSubCommands}} [命令]{{else}} [选项]{{end}}{{if .HasAvailableSubCommands}}

可用命令：{{range .Commands}}{{if or .IsAvailableCommand (eq .Name "help")}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

选项：
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

运行 "{{.CommandPath}} [命令] --help" 查看命令详情。{{end}}
`
)
