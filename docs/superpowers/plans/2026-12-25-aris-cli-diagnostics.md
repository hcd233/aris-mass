# Aris CLI 双语与诊断实施计划

> 执行要求：用 `superpowers:subagent-driven-development` 或 `superpowers:executing-plans` 逐项执行，使用 `- [x]` 跟踪步骤。未经用户要求不提交、不推送。

**目标：** 客户端严格禁止逻辑中的字符串和数值字面量，按系统语言展示中英文界面，增加结构化 Agent 状态和本地事件查询。

**架构：** 在现有 lintconv 的 AST 入口按路径增强检查。CLI 用进程级只读语言选择和成对常量，保留机器输出；Agent 将白名单事件写入独立日志，由 `logs` 只读回放，状态继续以守护锁和快照为准。

**技术栈：** Go 1.25.1、Cobra、Lip Gloss、Bubble Tea、Sonic、标准库 testing。沿用现有依赖。

**设计：** [Aris CLI：常量检查、双语界面与 Agent 本地诊断](../specs/2026-12-25-aris-cli-diagnostics-design.md)

## 全局约束

- 只在 `.worktrees/aris-cli-diagnostics-2026-12-25` 开发。每项先补测试，记录预期失败，再实现和回归。用 CodeGraph 定位，跨文件变换用 Serena，Go 编辑前按仓库要求加载技能、跑完整 `use-modern-go list`。
- `cmd/client/`、`internal/client/` 禁止逻辑内字符串和数字，包括空串、0/1；包内私有常量放 `consts.go`，共享用 `internal/common/constant` 或 `enum`。各任务负责自己范围内的历史迁移。不改变其他包规则。
- 不改协议、模型导出数据、任务控制行为、地址和凭据处理边界。`ARIS_LANG=zh|en` 优先，随后 macOS 系统首选、locale、英文。现有版本和 `status --json` 机器输出稳定。
- 仅使用临时 HOME、测试用例和假服务。不使用实际令牌、真实会话或线上请求。只构建 darwin/linux × amd64/arm64，CGO 关闭。

## 评审重点

1. 英文终端下系统首选为中文，或系统工具失效：前者中文，后者回退（任务 2）。
2. 负数、小数、空串和原始字符串，及兄弟目录 `clientx`：不能漏报或扩大范围（任务 1）。
3. 语言切换不能改变导出协议、选择键与破坏性操作确认语义（任务 3）。
4. 日志正在轮转、半行待补齐、文件被替换为符号链接：不能重复输出、泄漏或无限等待读取（任务 4）。
5. 守护进程断线、日志不可写、窄屏显示中文：不误判停机，不丢故障说明（任务 5、6）。

---

### Task 1：仅客户端的严格字面量规则

**文件：** `internal/tool/lintconv/{consts,rules_magic,source}.go`，`test/unit/lintconv/lintconv_test.go`。接口：复用 `lintconv.Run(args []string) Result`，新增内部 `isClientPath(path string) bool` 或等价路径判断。

- [x] 补 `TestClientLiterals`：用临时模块走目录和文件入口，断言 `magic.string` 包含空串、反引号、错误参数和拼接；`magic.number` 包含 0/1、-2、0o600、1.5、虚数、下标；`const`、tag、import 和邻目录的同一小数不报。
- [x] `go test -count=1 ./test/unit/lintconv` 应先因遗漏诊断失败。
- [x] `checkMagicBasicLit` 在通用阈值及调用豁免前处理客户端；不得产生双重诊断，保留其余规则。检查扫描路径规范化。
- [x] 重跑上述单测通过；`go run ./cmd/lint conv ./cmd/client ./internal/client` 对旧代码应能报出两类违规，作为迁移清单。

### Task 2：语言选择、基础命令与普通客户端

**文件：** 新建 `internal/client/i18n/{locale,consts}.go`，修改 `cmd/client/{main,root,init,status,model,update,version}.go`、`cmd/client/consts.go` 及 `internal/client/{setup,status,update,ui,config,api,atomicfile,executable}/` 相关文件。测试：`test/unit/client/i18n/locale_test.go`、`test/e2e/clientcmd/locale_test.go` 及受语言影响的既有测试。

**接口：** `i18n.Text(en, zh string) string` 按进程只读语言选择成对命名常量；`i18n.Resolve(override, preferred, lcAll, lcMessages, lang string) string` 独立测试优先级。命令层为 `agent logs` 禁止自动更新探测。基础命令与模型、Agent 不互相导入。

- [x] `TestResolve` 断言 `Resolve("", "zh-Hans-CN", "", "", "en_US.UTF-8") == "zh"`、无首选时 `LC_ALL=C` 覆盖中文、`zh_TW` 与未知语言回退、显式指定优先。`TestCLILocale` 检查根帮助、参数错误、无配置状态和机器输出；先运行 `go test -count=1 ./test/e2e/clientcmd -run TestCLILocale`，确认未本地化失败。
- [x] 实现 macOS 固定系统命令限时读取、纯函数选择和命令树初始化。帮助、默认提示、参数错误、各包交互文案和更新通知成对常量化，内部静态标识不翻译，清理各自目录违规。旧测试使用固定语言或明确预期。
- [x] `go test -count=1 ./test/unit/client/{i18n,setup,status,update,ui,config,api,noninteractive,atomicfile} ./test/e2e/clientcmd -run 'Test(Resolve|CLI|Version|Update|Init|Status|Render|Check|Terminal|Run)'` 通过。

### Task 3：模型导出向导和写入路径

**文件：** `internal/client/model/{consts,view,wizard,export,protocol,batch,commit,target,json,*_target,*_targets}.go`、`test/unit/client/model/wizard_test.go`、`test/e2e/clientcmd/model_export_test.go`。消费 `i18n.Text`；保留 `(*Wizard).View() string` 和原导出接口。

- [x] 新增 `TestModelExportLocale` 用受控语言分别验证模型选择、协议确认和取消文案，检查未确认不写、确认后文件的协议键不翻译；`go test -count=1 ./test/unit/client/model ./test/e2e/clientcmd -run 'TestModelExport'` 应先出现中文断言失败。
- [x] 只翻译展示、提示和安全错误，保持键盘操作、配置键、品牌、协议和写入数据；为数组下标、默认值、文件权限、分隔符等抽取有意义的常量。
- [x] `go test -count=1 ./test/unit/client/model ./test/e2e/clientcmd -run 'Model|Export|Wizard|Protocol|Target|MiniMax'` 通过，聚焦 lint 不报本目录字面量。

### Task 4：安全的本地事件存储与跟随

**文件：** `internal/client/agent/{log,log_file,log_read,consts}.go`、`internal/common/enum/agent_log.go`、`test/unit/client/agent/{log,log_write}_test.go`。接口：`agent.LogEntry` 仅含时间、级别、事件、可选原因、工具和计数；`agent.LogOptions{Tail int, Level string, Follow bool}`；`agent.ReadLogs(ctx context.Context, root string, opts LogOptions, emit func(LogEntry) error, onInvalid func()) error`。写入由包内日志对象负责，参数不接收任意错误或消息。命令按白名单事件码渲染。

- [x] `TestReadLogs` 断言先过滤再取尾部、`.1` 在前、0 条、非法级别/行数、缺失文件、损坏和超长行不泄密。`TestFollowLogs` 断言追加、半行补齐、改名轮转和取消；`TestLogPermissions` 拒绝链接、权限异常。先跑 `go test -count=1 ./test/unit/client/agent -run 'Log'` 确认新接口缺失。
- [x] 复用私有文件校验与 Sonic。仅守护进程持锁写 `agent.log`，0600、目录 0700，写前 5 MiB 轮转一次，保留 `.1`。逐条检查事件字段，限制行长，用有界尾部缓存；跟随按文件身份和偏移量衔接，响应 context 取消。
- [x] 重跑日志测试并用 `go test -race -count=1 ./test/unit/client/agent -run Log` 检查并发。

### Task 5：守护进程事件与历史常量迁移

**文件：** `internal/client/agent/{daemon,state,runner,catalog,report,outbox,device,lease,consts}.go` 和 `agent/{native,codex,pi}/`，`test/e2e/clientcmd/agent_test.go`、`test/unit/client/agent/runner_test.go`。消费任务 4 写入接口。保留现有 `Stop(ctx context.Context) error` 兼容入口，另提供 `StopWithResult(ctx context.Context) (bool, error)` 区分确实发出停止和原已停止；`Status` 暴露日志故障布尔值。

- [x] 扩展 `TestAgentDaemon` 断言注册拒绝和停机后仍可读到事件、断线仅首次与恢复各记录一次、不可写仍能启动并提示、轮转权限、诱饵值不落盘。运行 `go test -count=1 ./test/e2e/clientcmd -run TestAgentDaemon` 先确认无日志失败。
- [x] 持锁后注册前初始化，挂接连接转换、扫描与上报变化、任务开始/结果、配置改变及退出。守护和原生适配器错误按可信类型/原因码处理，迁移其余字面量，不改协议或时序。
- [x] `go test -count=1 ./test/unit/client/agent ./test/e2e/clientcmd -run 'Agent|Runner|Catalog|Codex|Pi'` 通过。

### Task 6：命令展示与交付门禁

**文件：** `cmd/client/{agent,agent_logs,consts,main,root}.go`、`internal/client/agent/{render,consts}.go`、`test/unit/client/agent/render_test.go`、`test/e2e/clientcmd/agent_logs_test.go`、`CONTEXT.md`。消费任务 2、4、5 接口；渲染分离于 `newAgentCommand() *cobra.Command`，终端宽度、颜色可测。

- [x] `TestAgentLogsCommand` 验证默认 50 条、`--tail/-n` 0…10000、`--level`、`--follow/-f`、`--json`、未配置离线使用及退出码。`TestAgentRender` 断言双语、窄屏、`NO_COLOR`、运行中但断连、工具降级与异常提示。先运行 `go test -count=1 ./test/e2e/clientcmd -run TestAgentLogsCommand` 确认命令缺失。
- [x] 复用 UI 组件实现启动告知、结果、分区状态、停止、日志纯文本与 JSONL。更新领域词汇。完成新旧文件字面量清零，保持现有回归约束。
- [x] `go test -count=1 ./test/unit/client/... ./test/unit/lintconv ./test/e2e/clientcmd`、`go test -race -count=1 ./test/unit/client/agent`、`make lint`、`make build-client-all` 和 `git diff --check` 分别要求退出码为 0。审查 diff、确认没有秘密与无关改动；只清理工作树构建产物，保留未提交成果供审阅。

## 最终验收记录

- 代码基线 `28a0228e`，独立工作树 `feature/aris-cli-diagnostics-2026-12-25`。严格检查在原客户端检出 942 处，迁移后全仓 `make lint` 的规范与静态检查均通过。静态工具使用 CI 的 v2.12.2 与单独缓存，避免其他工作树遗留路径。
- 中英文分别运行客户端、命令树、lintconv、clientcmd E2E，各 14 个包通过；Agent、API、模型和初始化四包竞态检查通过。按 CI 常规 Go 测试范围本地执行，159 个包返回 `ok`。`make build-client-all` 四个目标编译通过，仅在 macOS arm64 实机跑过。
- 终审修正了满管道下的跟随取消、配置已提交与恢复提示、交互错误中英文混杂、未知命令被帮助或版本选项掩盖，补充真实进程与文件结果回归。2 万条合成日志验证默认尾数、零条及先筛选再取最后 10000 条。
- 已知边界：`aris agent logs --json extra` 属于非法位置参数，仍返回本地化 stderr、退出 1、stdout 为空；脚本应依据退出码而非错误文案。持续写阻塞下的跟随取消依赖 CLI 为单命令进程，不能直接把这段命令入口作为长驻宿主接口使用。
