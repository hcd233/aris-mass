# Agent 连接 · 三端与联合验收实施计划

> **实施记录**　A1–A6、C1–C6、W1–W6、J1–J2 已按顺序实施。下文保留实施前的分工、接口草案与测试步骤。实际协议见[接口与状态机](../specs/2026-12-24-agent-connections-flows.md)，可复现的验证步骤和实测范围见[三端联调](../../../test/e2e/agent_connection/README.md)。

**目标**　在「Agent → 连接」操作当前账号机器上的 Codex、Pi 原生会话，并在关闭网页后继续接收同一任务的回复。

**架构**　机器上的守护进程持有原生会话和执行权，API 管理归属、暂存清单与连续事件，Web 根据当前目标订阅。断点恢复依赖已确认的事件序号。重开网页只恢复阅读，不启动另一轮模型调用。

**技术栈**　Go 1.25.1、Cobra、Huma / Fiber v3、Redis Streams、Next.js 静态导出、Vitest、临时 Playwright 浏览器环境。

**设计依据**　[对应设计](../specs/2026-12-23-agent-connections-design.md) · [字段与事件协议](../specs/2026-12-23-agent-connections-api-design.md)

**跨端索引**　[11 个新增接口](../specs/2026-12-24-agent-connections-flows.md#1-接口总表) · [5 条调用链路](../specs/2026-12-24-agent-connections-flows.md#2-机器接入) · [6 张状态图](../specs/2026-12-24-agent-connections-flows.md#6-状态机) · [异常与重试](../specs/2026-12-24-agent-connections-flows.md#7-失败与重试)

**调用方向**　Web 的 6 个接口面向用户操作，CLI 的 5 个接口负责登记、上报、轮询、事件确认和下线。[完整路径与实现位置](2026-12-24-agent-connections-api.md#新增接口与实现位置)列在 API 计划开头。

## 全局约束

- 本计划在 `feature/agent-connections-2026-12-23` 工作树中执行。阅读 [工作流](../../agents/workflow.md)、[代码工具](../../agents/code-tools.md)、[Go 约束](../../agents/go-backend.md)、[Web 约束](../../agents/web-frontend.md)、[根术语](../../../CONTEXT.md) 和 [Web 术语](../../../web/CONTEXT.md)。
- 首期原生操作为 history、create、send、rename、archive。仅操作已有工具发现的目录及启动目录。无可靠能力时禁用并注明原因。命令范围为 `aris agent start` 和配套 `status`、`stop`。
- 协议 v1。API Key、设备凭据只在 CLI 使用，浏览器走 JWT。以 userId、machineId、harness、workspaceId、sessionId 隔离，不能凭目标 ID 获得权限。全程不接生产用户、真实凭据或个人会话。
- 只保证同一任务在有效期内幂等受理、同一批次不重复执行。工具进程意外退出、机器停止或 Redis 数据丢失后存在不确定结果，须提示检查本机，不可自动重跑。
- 使用现有工作树共享的 Web 依赖。执行真实 Go 测试前仅在缺失时补 `internal/web/dist/index.html` 占位文件，不能覆盖已有构建产物。

## 评审重点

1. J1　提交、领取与事件三种回执分别丢失及同时丢失时，原生 prompt 调用次数都为 1。
2. J1　两个实例之间切换读写时，收到第 3 条后只补 4、5，不出现两个终态。
3. J1　另一账号管理员、同名机器、已归档会话和吊销凭据都无法复用旧目标读取或执行。
4. J2　浏览器关页后任务仍在执行。清空浏览器内存重开、另一浏览器已发新轮次和离线恢复都显示正确内容。
5. J2　归档非当前会话、工具报告失败或守护进程停止时，不清除其他草稿、不误报成功、不发第二条消息。

---

## 实施顺序

| 顺序 | 独立计划 | 完成标志 |
| --- | --- | --- |
| 1 | [API 与共享协议 · A1–A6](2026-12-24-agent-connections-api.md) | A1 先冻结协议和样例。随后完成隔离存储、领取、连续确认及 11 个 HTTP 端点 |
| 2 | [CLI 守护进程 · C1–C6](2026-12-24-agent-connections-cli.md) | 用隔离 HOME 和受控原生工具验证后台运行、同步、会话操作、停止及四平台构建 |
| 3 | [Web 控制台 · W1–W6](2026-12-24-agent-connections-web.md) | 复用现有会话详情与仪表盘标题，浏览器验证三级菜单、改名、归档、发送与恢复，六种宽度通过 |
| 4 | 本文 J1–J2 | 两个 API 副本、一个隔离 Redis、真实 CLI 二进制、两个可控原生工具与真实浏览器联合验证 |

A1 完成后，两端可先分别用假 API 和受控流验证。切换到联合验收时必须通过真实 HTTP 和实际 CLI 进程。依次核对 20 项任务，每项中测试先失败再实现。用例复现的问题回到所属任务的源文件修复，保留回归用例。

## 开始实现前

- 检查 `rtk git status --short` 与 `rtk git branch --show-current`。保留用户改动。在本工作树按仓库规则读取 Serena 工程记忆，用 CodeGraph 定位符号，跨文件重构走 Serena。
- 启用 `ponytail` 和 `test-driven-development`。写 Go 前加载 `use-modern-go`、`golang-naming`、`golang-code-style`、`golang-samber-lo`、`golang-samber-mo`。按文件附加 `huma-dto-conventions`、`golang-uber-fx`、`golang-spf13-cobra` 或 `golang-spf13-viper`。先以 `rtk proxy sh .agents/skills/external/use-modern-go/scripts/run-tool.sh list --file-path internal/router/cli.go` 完整读取指南，CLI 阶段将路径换为 `cmd/client/root.go`。
- 确保测试可启动临时 Redis，浏览器依赖按 [现有说明](../../../test/e2e/web_glass/README.md) 放到独立临时目录。记录缺失的实机环境。禁用测试工具向公网发送对话，不能借用本机个人配置补足覆盖。
- 执行 A1–A6，核对 `TaskInput`、`TaskSummary`、`Event`、`StreamEvent` 和表中路由。短 ID 只作样例别名。
- 执行 C1–C6，核对同会话锁、原生绑定和权限降级。
- 执行 W1–W6，按[布局回归标准](../specs/2026-12-23-agent-connections-web-design.md#选择栏与对话框宽度)在六种视口宽度下，将设备、Harness 和会话名称从短名同时换成超长名称。确认输入框的位置和宽度变化均不超过 1 px，页面无横向溢出。

## 文件与职责

| 任务 | 创建 | 修改 | 测试 |
| --- | --- | --- | --- |
| J1 断链与跨副本回放 | `test/e2e/agent_connection/harness_test.go`<br>`test/e2e/agent_connection/faults_test.go` | — | `test/e2e/agent_connection/resume_test.go`<br>`test/e2e/agent_connection/fixtures/requests/resume.json` |
| J2 真实浏览器关页、重开与会话管理 | `test/e2e/agent_connection/browser.cjs`<br>`test/e2e/agent_connection/README.md` | `CONTEXT.md`<br>`web/CONTEXT.md` | `test/e2e/agent_connection/browser_test.go` |

路径均相对工作树根目录。下文用断言伪代码给出测试输入和期望，命令在根目录执行。每项最后核对本行文件与 `rtk git status --short`、`rtk git diff --check`，含新增文件。提交信息仅划分改动范围，获得用户提交授权后才可提交。

### J1　断链与跨副本回放

**文件**　上表 J1 行。harness_test.go 装配两个副本和受控工具，faults_test.go 只丢弃已提交操作的回执。

**接口**　使用 A2 的隔离 Redis、A6 路由、C6 客户端二进制与两套协议夹具。提供 `startAgentStack(t *testing.T, harness string) *agentStack`，该测试环境提供回环地址、请求计数器和可释放的事件屏障。

- 在本行测试文件编写 `TestAgentResumeAcrossReplicas`。

```text
for harness in [codex,pi]:
  for lost in [submitResponse,pollResponse,ack4,allThree]:
    assert acceptedTasks == 1 && promptCalls == 1 && nativeSessionID == s01
    assert stream(A,after=0).take(3).seq == [1,2,3]
    assert stream(B,after=3).seq == [4,5] && stream(B,after=0).seq == [1,2,3,4,5]
    assert terminalCount == 1 && otherUser.read == 10003
assert offlineOldBoot.cannotWrite && revokedKey.cannotPoll && archivedBody.unreadable
```

- 运行 `rtk go test -count=1 -run '^TestAgentResumeAcrossReplicas$' ./test/e2e/agent_connection/`，预期未装配可阻断回执的跨副本测试环境。
- 在临时 HOME 注册两台同名机器和第二个账号，固定使用隔离的原生进程替身。A 收到任务，B 交付，A 接受 1–3 后阻塞工具。确认首包可读后中断网页读取。
- 按表逐次在服务端写入后丢弃响应。放行工具，B 接收 4、5。让第二实例从 3 补读，两个实例从 0 各读一遍。按原生标准输入计数，不用 HTTP 请求次数代替 prompt 次数。
- 覆盖启动批次更换、吊销 Key、同名工具目录错配、归档时旧读者仍阻塞。触发 Redis 不可用，断言拒绝新任务且不降级为内存执行。
- 重跑 `rtk go test -count=1 -run '^TestAgentResumeAcrossReplicas$' ./test/e2e/agent_connection/`，预期通过，两套工具在所有回执故障下只执行一次且无越权。
- 核对变更范围。建议提交信息为 `test(agent): 验证跨副本回放和回执丢失`。

### J2　真实浏览器关页、重开与会话管理

**文件**　上表 J2 行。browser_test.go 管理服务、临时用户与浏览器子进程，browser.cjs 操作实际导出页，README 记录运行环境及兼容性。

**接口**　使用 J1 的 startAgentStack 和 W6 的 web/out，测试会话只使用临时账号，避开外部 OAuth。提供 `TestAgentBrowserResume(t *testing.T)` 与按平台和工具版本记录的验收表。

- 在本行测试文件编写 `TestAgentBrowserResume`。

```text
assert closePage(after=3).daemonRunning && reopen().firstAfter == 0
assert disconnectOnly(after=3).nextAfter == 3 && promptCount == 1
assert questionCount == 1 && answer == "重连时跳过了离线期间的消息。"
assert secondBrowser.finishes(r02).offlineReopen.latest == r02
assert rename.done.nativeTitle == selectedTitle && delete(cancel).nativeChanged == false
assert archiveOther.done.restorable && currentDraft == original
assert stopDaemon.runningTask == interrupted && restart.promptCount == 1
```

- 运行 `rtk env NODE_PATH="$browser_deps/node_modules" go test -count=1 -run '^TestAgentBrowserResume$' ./test/e2e/agent_connection/`，预期浏览器测试尚未连接真实 API 和 CLI。
- 同源提供 web/out 和测试 API。两端交换屏障信号，浏览器在第三条后分别断网和彻底关页，工具继续。重开复核请求游标、真实渲染文本、运行状态和独立执行计数。
- 分别打开 Pi 与 Codex 原有会话，创建、继续、行内改名、取消删除与确认归档。读回隔离原生端的可见记录和归档结果。验证前台操作期间另一条会话继续生成，草稿保持原样。
- 增加另一浏览器完成新任务后机器离线、history 过期、扫描失败、主动停止、旧账号回调迟到的场景。核对本地存储只有定位字段。无浏览器依赖时给出环境原因，专项验收不得把跳过记为通过。
- 在两个 CONTEXT 文件区分原生会话、网关会话、连接任务和已应用序号。README 分开标识协议夹具、可控进程、真实工具版本及实机验证结果。
- 重跑 `rtk env NODE_PATH="$browser_deps/node_modules" go test -count=1 -run '^TestAgentBrowserResume$' ./test/e2e/agent_connection/`，预期通过，恢复、归档和中断均有浏览器及本机两份证据。
- 核对变更范围。建议提交信息为 `test(agent): 覆盖浏览器关页恢复与原生管理`。

## 交付检查

- 依次运行 `rtk make lint`、`rtk make test`、`rtk make build-client-all`、`rtk make web-lint`、`rtk env -u NEXT_PUBLIC_API_BASE_URL npm --prefix web run build -- --webpack`。各自退出码为 0，再执行 W6、J1、J2 的专项回归。
- 逐项记录工具版本、操作系统、响应是否真实流式、关页恢复游标和原生执行次数。未在实际工具版本验证的能力不标为实测通过。普通会话详情、分享、客户端状态、探活及模型导出无行为变化。
- 用 `ponytail-review` 和 `verification-before-completion` 审查实际差异和验证结果。确认无密钥、开发预览、临时文件或工作树软链被纳入产品。提交前沉淀可复用工程记忆。提交、推送和发布遵照仓库明确授权规则。
