# 设计文档 · Aris Agent 开机自启与故障自愈

日期：2026-12-25　｜　分支：`feature/agent-autostart-2026-12-25`
关联：[CLI 设计](2026-12-23-agent-connections-cli-design.md) · [流程与状态机](2026-12-24-agent-connections-flows.md)

## 1. 意图与背景

当前 `aris agent start` 重新执行 `aris` 二进制，启动脱离终端的后台子进程（`Setsid`），子进程持有 `~/.aris/agent/daemon.lock` 排他文件锁，向服务端注册并长轮询，把摘要写入 `status.json`。`aris agent status` 以锁判定存活，锁释放即显示「已停止」。

用户遇到两类故障：机器重启后 agent 不再运行；运行中 agent 退出后 `status` 显示「已停止」。原因是系统层面没有任何服务注册，进程意外退出后也没有监督者拉起。首期 [CLI 设计](2026-12-23-agent-connections-cli-design.md#1-用户入口与授权范围) 明确把「系统开机自启」列为不在本期范围，本设计补齐该能力。

## 2. 目标、非目标与反目标

### 目标

1. 用户执行一次 `aris agent start` 后，无需额外命令：机器重启/用户登录后自动拉起本机 Agent。
2. 进程意外退出（崩溃、SIGKILL、OOM、注册阶段网络错误）由操作系统监督者自动重启，带退避节流。
3. 显式 `aris agent stop` 后，进程不重启，且重启机器后仍保持停止，直到下次 `aris agent start`。
4. 自愈后使用新 `bootId` 重新注册，不重放上一批次未确认的操作。

### 非目标

- root LaunchDaemon / 未登录前的开机启动；自动安装 Codex、Pi；自动登录；Windows 支持；服务端协议改动。

### 反目标

- 用户未显式 `aris agent start` 前擅自启动守护进程读取本机会话。
- 显式停止后再被自动拉起，或认证失败、配置变更触发无限重启循环。
- 服务单元中包含 API Key、会话路径或其它凭据；引入第二个自研常驻监督进程。

## 3. 约束

- 复用现有 `internal/client/agent/` 私有目录、`daemon.lock`、`status.json`、`atomicfile`、`executable.Path`、`i18n` 与锁内批次语义。
- 服务单元只写绝对路径、固定参数与经过过滤的绝对 PATH 目录，不含密钥、用户文本或完整终端环境；私有目录 0700、文件 0600。
- 服务工作目录固定为 `$HOME`，不依赖用户敲命令时的 cwd；Codex/Pi 工作目录仍由各自原生记录提供。
- `install.sh` 与 `aris update` 均把二进制固定安装在 `~/.aris/bin/aris`，服务单元记录安装时解析后的绝对路径，升级后无需重装服务。
- macOS LaunchAgent 在用户登录时加载；Linux systemd --user 在用户会话启动时加载。若要在「未登录」时即启动，需用户自行执行 `loginctl enable-linger "$USER"`；本功能不自动修改系统登录配置。
- 服务安装失败不阻断当次 `aris agent start`，但向 stderr 输出脱敏告警。

## 4. 已定设计

### 4.1 启用标记与命令语义

新增 `~/.aris/agent/autostart`（0600 空文件）作为「用户已授权常驻」的持久标记。

| 命令 | 行为 |
| --- | --- |
| `aris agent start` | 幂等安装/刷新服务单元 → 写 `autostart` → 按现有流程显示授权提示、启动后台实例并等待握手 |
| `aris agent stop` | 删除 `autostart` → 按现有流程写停止标记并等待原批次退出 |
| `ARIS_AGENT_FOREGROUND=1 aris agent start`（前台环境变量模式，不新增 cobra 命令） | 仅由服务单元调用；`autostart` 缺失时直接 exit 0；否则前台运行守护进程 |
| `aris agent status` / `logs` | 保持只读与现有语义不变 |

不新增用户可见命令。首次运行 `aris agent start` 的授权提示仍由前台命令给出，服务不会绕过用户授权。

### 4.2 服务单元与幂等安装

- **macOS**：`~/Library/LaunchAgents/top.lvlvko.aris.agent.plist`
  - `RunAtLoad = true`
  - `KeepAlive = { SuccessfulExit = false }`（仅非零退出重启，正常退出不重启）
  - `ThrottleInterval = 10`（崩溃重启节流秒数）
  - `WorkingDirectory = $HOME`，`ProgramArguments = [<exe>, "agent", "start"]` 且 `EnvironmentVariables.ARIS_AGENT_FOREGROUND = 1`
  - `EnvironmentVariables = { PATH = <绝对目录按原序去重，以 ":" 连接> }`，保证自启后仍能发现 Codex / Pi
- **Linux**：`~/.config/systemd/user/aris-agent.service`
  - `Type = simple`、`WorkingDirectory = %h`、`ExecStart = <exe> agent start` 且 `Environment = "ARIS_AGENT_FOREGROUND=1"`
  - `Restart = on-failure`、`RestartSec = 10s`
  - `Environment = "PATH=<绝对目录按原序去重，以 ":" 连接>"`，与 macOS 同口径
  - `[Install] WantedBy = default.target`，并幂等创建 `~/.config/systemd/user/default.target.wants/aris-agent.service` 软链，不依赖 `systemctl enable`

单元用临时文件 + `rename` 原子写入；内容一致时不重写，避免无谓 mtime 变化。PATH 取 `aris agent start` 调用时环境变量中的绝对目录，与现有 `daemon.launch` 保持一致并去重。仅支持 `darwin` 与 `linux`，其它平台安装服务返回不支持并告警。

### 4.2.1 立即激活与降级

仅写单元文件只能保证下次登录生效，无法让**本次会话**的崩溃自愈。因此 `aris agent start` 在写单元与 `autostart` 后按序执行：

1. 尝试激活 OS 服务：macOS 执行 `launchctl bootstrap gui/$UID <plist>`（失败则尝试 `launchctl load -w <plist>`），Linux 执行 `systemctl --user daemon-reload` 与 `systemctl --user start aris-agent.service`。
2. 激活成功则由服务启动 `ARIS_AGENT_FOREGROUND=1 aris agent start`，`start` 复用 `ReadStatus` 轮询等待注册完成后返回；此后守护进程由 OS 监督，崩溃自动重启。
3. 激活不可用或失败（如无用户级 systemd、无 GUI session、测试临时 HOME）则回退到现有脱离终端的 `Start()` 后台模式，返回与今天一致的结果，并在 stderr 给出一次脱敏提示；服务单元仍已安装，下次登录时生效。

`aris agent stop` 删除 `autostart` 并写停止标记；由服务启动的进程以退出码 0 结束，监督者不再重启。卸载服务不是必需的：单元空闲驻留，直到下次 `start` 或登录。

### 4.3 前台守护进程与退出码契约

复用 `startup` 与 `serve`，省略 fd 3/4 父子握手管道，传入只记录失败码的 sink 与已关闭的 `accepted` channel；`signal.NotifyContext` 处理 SIGTERM/SIGINT，`lock.watch` 检测锁失效。

为保持现有握手语义不变，将 `serve` 的 `ready *os.File` 抽象为最小接口（写单字节失败码），并让 `serve` 返回包含失败码与「是否可重启」的 `serveOutcome`；前台模式据此决定退出码，父子管道模式保持原行为。

| 退出情形 | `ARIS_AGENT_FOREGROUND=1 aris agent start` 退出码 | 监督者行为 |
| --- | --- | --- |
| 显式停止标记 / SIGTERM / SIGINT / 锁失效 | 0 | 不重启 |
| 认证失败、协议拒绝、配置变更、设备文件损坏、配置无效 | 0 | 不重启（避免死循环，用户可修好后重新 `start`） |
| 注册失败（网络/服务不可用）、状态写入失败与其它未预期错误 | 1 | 按节流间隔重启 |
| panic / SIGKILL / OOM | 非 0 | 按节流间隔重启 |

CLI 入口已有「错误 → `os.Exit(1)`，nil → 0」语义，无需改动 `main.go`。自愈重启会生成新 `bootId` 与设备锁，服务端心跳超时兜底旧批次下线；运行中的任务按原契约不重放。

## 5. 留给实现者与验收

1. 单元测试：plist/unit 渲染内容、幂等与原子写、`autostart` 标记读写、退出码映射、`Run` 在标记缺失时直接返回。
2. 端到端测试：真实二进制下 `start` 安装单元并写标记、`stop` 清除标记、`run` 无标记 exit 0、注册失败 exit 1、前台模式 SIGTERM 优雅退出、崩溃（SIGKILL）后由测试驱动监督者重启并重新注册。
3. 交叉编译 darwin/linux 的 amd64/arm64。
4. 同步更新 `CONTEXT.md` 的「本机 Agent」术语，并在 `2026-12-23-agent-connections-cli-design.md` 注明开机自启已由本设计补齐。
5. 实测：本机（macOS）核对 `launchctl print gui/$UID/top.lvlvko.aris.agent` 加载结果与 SIGKILL 后自动重启；Linux 无 systemd 时以单元内容静态断言与真实二进制退出码为准。
