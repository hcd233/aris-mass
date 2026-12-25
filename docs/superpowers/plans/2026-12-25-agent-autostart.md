# Aris Agent 开机自启与故障自愈 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `aris agent start` 一次即注册用户级开机自启服务，并在进程意外退出时由 OS 监督者自动拉起，显式停止与不可恢复错误不重启。

**Architecture:** 复用现有 `internal/client/agent` 的私有目录、排他锁与注册握手；新增 `autostart` 持久标记与 darwin/linux 服务单元安装、立即激活；新增 `ARIS_AGENT_FOREGROUND=1 aris agent start` 前台守护模式，由 serveOutcome 区分退出码；启动优先交给 OS 监督者，不可用时降级为原脱离终端后台模式。

**Tech Stack:** Go 标准库（os/exec、text/template、syscall、context）、项目已有 `atomicfile`、`executable`、`i18n`、`cobra`、`ierr`、`sonic`；macOS launchd、Linux systemd --user。

**Spec:** docs/superpowers/specs/2026-12-25-agent-autostart-design.md

## Global Constraints

- 仅支持 darwin / linux，amd64 / arm64；不新增第三方依赖。
- 服务单元不含 API Key、会话路径或用户文本；只含绝对路径、固定参数与过滤后的绝对 PATH 目录。
- 私有目录 0700、文件 0600，复用 `atomicfile.Write` 原子替换；不跟随不可信符号链接。
- 保留 `daemon.lock`、`status.json`、`stop-<bootId>` 的既有语义与所有现有 e2e 行为。
- superpowers 文档使用中文；Go 代码按项目 `docs/agents/go-backend.md` 与 Go Skills 清单执行。

## Review Focus

- 认证失败 / 配置变更 / 设备文件损坏后不能被监督者反复重启（Task 3 的退出码映射测试）。
- 服务单元 PATH 缺失导致自启后 Codex/Pi 全 missing（Task 1 的 PATH 过滤与单元渲染测试）。
- 立即激活失败时必须降级为原后台模式，且不能出现双进程抢锁（Task 4 的降级测试）。
- 显式 `aris agent stop` 后跨重启保持停止（Task 2 的标记生命周期测试）。
- 前台模式 SIGTERM / 锁失效时必须优雅退出 0 并上报 offline（Task 3 的真二进制退出码测试）。

## File Structure

- `internal/client/agent/autostart.go`：`autostart` 标记读写。
- `internal/client/agent/service.go`：服务安装入口、绝对 PATH 过滤、错误脱敏告警文案。
- `internal/client/agent/service_darwin.go` / `service_linux.go` / `service_other.go`：平台单元渲染、幂等安装与激活。
- `internal/client/agent/run.go`：`Run(ctx, version)` 前台守护模式、`serveOutcome` 与 ready sink。
- `internal/client/agent/daemon.go`：`serve` 返回 `serveOutcome`；`StartWithNotice` 接入安装/激活/降级。
- `cmd/client/agent.go`：`ARIS_AGENT_FOREGROUND` 环境变量分支；`start` 传入 warn 回调。
- `test/unit/client/agent/service_test.go`：单元渲染、幂等、autostart 标记、退出码分类。
- `test/e2e/clientcmd/agent_autostart_test.go`：真实二进制的 start/stop/run/激活降级与崩溃重启。

## Tasks

### Task 1: autostart 标记与服务单元安装

**Files:**
- Create: `internal/client/agent/autostart.go`
- Create: `internal/client/agent/service.go`
- Create: `internal/client/agent/service_darwin.go`, `service_linux.go`, `service_other.go`
- Test: `test/unit/client/agent/service_test.go`

**Interfaces:**
- Consumes: `config.Paths`, `atomicfile.Write`, `executable.Path`, `openAgentDir`, `privateFileMode`.
- Produces:
  - `func enableAutostart(paths config.Paths) error`
  - `func disableAutostart(paths config.Paths) error`
  - `func autostartEnabled(paths config.Paths) bool`
  - `func installService(paths config.Paths, exe string, pathDirs []string) error`
  - `func activateService(ctx context.Context) (bool, error)`（bool 表示 OS 监督者是否已接管）

- [ ] **Step 1: 写失败测试**（`service_test.go`）覆盖：enable/disable/enabled 幂等；`servicePathDirs` 过滤相对路径、去重、保留顺序；darwin plist 含 `RunAtLoad`、`SuccessfulExit=false`、`ThrottleInterval`、`WorkingDirectory`、`EnvironmentVariables.PATH`、`ProgramArguments` 且无 API Key；linux unit 含 `Restart=on-failure`、`RestartSec=10s`、`Environment="PATH=..."`、`WantedBy=default.target` 与 wants 软链；内容相同不重写文件（mtime 不变）；不支持平台返回错误。
- [ ] **Step 2: 运行测试确认失败**：`go test ./test/unit/client/agent -run TestService`
- [ ] **Step 3: 实现上述接口**。plist/unit 用 `text/template` 或 `fmt.Sprintf` 生成，XML/ini 特殊字符转义；`os.MkdirAll` 建服务目录，临时文件 + `os.Rename` 原子写；激活调用 `launchctl bootstrap gui/$UID` / `launchctl load -w` 与 `systemctl --user daemon-reload && systemctl --user start aris-agent.service`，失败返回 error 由上层降级。
- [ ] **Step 4: 运行测试确认通过**：`go test ./test/unit/client/agent -run TestService`

### Task 2: start/stop 接入标记与降级

**Files:**
- Modify: `internal/client/agent/daemon.go:53-104`, `internal/client/agent/state.go:223-231`
- Modify: `cmd/client/agent.go:24-42`

**Interfaces:**
- Consumes: Task 1 的 `enableAutostart`、`disableAutostart`、`installService`、`activateService`。
- Produces: `StartWithNotice(ctx, cwd, version string, notice, warn func(string)) (Status, error)`；`Stop` 删除 `autostart` 标记。

- [ ] **Step 1: 写失败测试**（`test/e2e/clientcmd/agent_autostart_test.go`）：临时 HOME 下 `start` 写入 `~/.aris/agent/autostart` 与服务单元；`stop` 删除标记且单元仍在；`start` 激活失败时仍成功启动（降级），warn 回调收到脱敏提示。
- [ ] **Step 2: 运行确认失败**：`go test ./test/e2e/clientcmd -run TestAgentAutostart`
- [ ] **Step 3: 实现**。`StartWithNotice` 在 notice 之后依次 enableAutostart、installService（失败则 warn 并跳过激活）、`activateService`：若激活成功则复用 `s.waitRegistered(ctx)` 等待服务启动的守护进程并填入 Host/Name；否则走原 `in.launch(ctx)`。`Stop` 在写停止标志前删除 `autostart`（删除失败按 stop 失败处理）。
- [ ] **Step 4: 运行确认通过**：`go test ./test/e2e/clientcmd -run TestAgentAutostart`

### Task 3: 前台守护模式与退出码契约

**Files:**
- Create: `internal/client/agent/run.go`
- Modify: `internal/client/agent/daemon.go:290-388`
- Modify: `cmd/client/agent.go:13-22`

**Interfaces:**
- Consumes: `startup`、`serve`、`openAgentDir`、`lockDaemon`、`lock.watch`、`NewEventLog`。
- Produces:
  - `type serveOutcome struct { code byte; restartable bool; err error }`
  - `type readySink interface { Write([]byte) (int, error) }`
  - `func Run(ctx context.Context, version string) error`（`autostart` 缺失返回 nil；终端错误返回 nil；可重启错误返回 error）
  - `func (s startup) serve(ctx context.Context, lock *daemonLock, ready readySink, accepted <-chan struct{}) serveOutcome`

- [ ] **Step 1: 写失败测试**：单元测 `serveOutcome` 到 `Run` 退出码映射（authFailed/protocolRejected/configChanged/context.Canceled/ErrConfigChanged → nil；registerFailed/未预期错误 → 非 nil；`autostart` 缺失 → nil）；e2e 测真实二进制 `ARIS_AGENT_FOREGROUND=1 aris agent start` 在无标记时 exit 0、注册失败时 exit 1、前台运行收 SIGTERM 后 exit 0 且服务端收到 offline。
- [ ] **Step 2: 运行确认失败**：`go test ./test/unit/client/agent -run TestRunExit && go test ./test/e2e/clientcmd -run TestAgentRun`
- [ ] **Step 3: 实现**。`serve` 各返回点填充 `serveOutcome`；`notifyFailure` 同时写 `ready` 并返回写入错误；`child()` 适配返回 `outcome.err`；`Run` 构造 cwd=`$HOME` 的 `startup`，检查 `autostart`，持锁后以 `signal.NotifyContext` 与 `lock.watch` 调用 `serve`(`readySink`=`io.Discard` 适配，`accepted`=已关闭 channel)，按 outcome 决定是否返回 error。`cmd/client/agent.go` 在 `StartWithNotice` 入口识别 `ARIS_AGENT_FOREGROUND=1` 并转入 `Run`。
- [ ] **Step 4: 运行确认通过**：`go test ./test/unit/client/agent -run TestRunExit && go test ./test/e2e/clientcmd -run TestAgentRun`

### Task 4: 崩溃自愈与文档同步

**Files:**
- Modify: `CONTEXT.md`
- Modify: `docs/superpowers/specs/2026-12-23-agent-connections-cli-design.md:25`
- Test: `test/e2e/clientcmd/agent_autostart_test.go`

- [ ] **Step 1: 写端到端测试**：受控监督循环（模拟 launchd/systemd 的 `Restart=on-failure`）反复执行 `ARIS_AGENT_FOREGROUND=1 aris agent start`，对前台进程发 SIGKILL 后断言新 bootId 重新注册；写停止标记后断言退出码 0 且监督循环不再重启。
- [ ] **Step 2: 运行确认失败**：`go test ./test/e2e/clientcmd -run TestAgentSupervisor`
- [ ] **Step 3: 实现/调整**：确保 `Run` 对 SIGKILL 无残留锁、新 bootId 注册与停止码 0 语义正确；同步 `CONTEXT.md`「本机 Agent」术语和 CLI 设计文档中「开机自启不在本期范围」的备注，注明 Linux 未登录自启需 `loginctl enable-linger`。
- [ ] **Step 4: 运行确认通过**：`go test ./test/e2e/clientcmd -run TestAgentSupervisor`
- [ ] **Step 5: 全量验证**：`make lint`、`go test ./test/unit/client/... ./test/e2e/clientcmd/...`、四个平台交叉编译 `cmd/client`。
