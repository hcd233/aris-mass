# Agent 连接 · CLI 守护进程实施计划

> **实施记录**　C1–C6 已接入 [aris agent](../../../cmd/client/agent.go)，支持 Codex、Pi 和后台进程控制。下文保留实施前的分工、接口草案与测试步骤。实际协议见[接口与状态机](../specs/2026-12-24-agent-connections-flows.md)，可复现的验证步骤和实测范围见[三端联调](../../../test/e2e/agent_connection/README.md)。

**目标**　运行 `aris agent start` 后在后台发现 Codex 和 Pi，在指定目录安全操作原会话并持续上报。

**架构**　使用本机文件锁持有唯一实例，长轮询主动连接控制面。调度器只认识稳定 ID 和统一事件，适配器独占原生进程并核对实际目标。网页离开不影响子进程。

**技术栈**　Go 1.25.1、Cobra、Sonic、标准库进程与 HTTP、Unix 文件锁、Codex App Server、Pi RPC。

**设计依据**　[对应设计](../specs/2026-12-23-agent-connections-cli-design.md) · [实施顺序与联合验收](2026-12-24-agent-connections.md) · [字段与事件协议](../specs/2026-12-23-agent-connections-api-design.md)

**跨端索引**　[11 个新增接口](../specs/2026-12-24-agent-connections-flows.md#1-接口总表) · [5 条调用链路](../specs/2026-12-24-agent-connections-flows.md#2-机器接入) · [6 张状态图](../specs/2026-12-24-agent-connections-flows.md#6-状态机) · [异常与重试](../specs/2026-12-24-agent-connections-flows.md#7-失败与重试)

守护进程调用 5 个端点。按[接入与定时上报](../specs/2026-12-24-agent-connections-flows.md#2-机器接入)、[原生执行](../specs/2026-12-24-agent-connections-flows.md#4-生成与变更)、[单项租约](../specs/2026-12-24-agent-connections-flows.md#64-cli-单项执行与事件确认)核对先后顺序。

## 全局约束

- 先完成 [API 计划](2026-12-24-agent-connections-api.md) 的 A1。按总计划运行 Go 前置检查。客户端只依赖轻量协议包和现有 CLI 组件。
- 首期 darwin / linux × amd64 / arm64。仅显式启动，无开机自启、入站监听、安装或代登录。保留 `aris status --json`、初始化及更新流程的原行为。
- 只从启动时的可信 PATH 解析工具绝对路径，固定参数、标准输入传值。不得把网页文本插入 shell，不自动扩大权限或批准操作。
- 扫描阶段只发元数据。凭据、原生文件名、用户正文、stderr、推理与工具参数不进入日志或状态文件。对话仅通过有权限的任务事件传出。
- 用临时 HOME、隔离工作目录、假 API 和受控工具进程验证。禁止读取开发者真实会话或发起计费调用。

## 评审重点

1. C1、C5　旧配置回退和跨主机重定向不能造成换号后接单或泄漏凭据。
2. C2　同名目录、符号链接替换与启动目录消失时不会写错位置。
3. C3　异步到达的其他线程事件与已有完整文本不会混入当前增量。
4. C4　Pi 的分支、写到一半的末行和自动重试不得造成历史泄漏或提前报成功。
5. C5、C6　迟到的租约、陈旧 PID、并发启动或无法注册不留下可执行的孤儿进程。

---

## 接口约定

`wire` 指 `internal/common/agentwire`。C1 提供每个动作的具体请求，C2 的 `native.Adapter` 由 C3 与 C4 分别实现。适配器仅生成不带序号的事件，C5 统一编号并在确认后释放。使用固定时钟、进程管道和 context 同步测试。所有 JSON 样例放在对应 fixtures 目录，测试输入中的 b1、r01 等在编码前替换为有效 ID。

## 文件与职责

| 任务 | 创建 | 修改 | 测试 |
| --- | --- | --- | --- |
| C1 设备身份与出站请求 | `internal/client/agent/device.go`<br>`internal/client/api/agent.go`<br>`internal/client/api/agent_transport.go` | `internal/client/api/consts.go` | `test/unit/client/agent/transport_test.go`<br>`test/unit/client/agent/fixtures/poll.json` |
| C2 目录映射与清单发布 | `internal/client/agent/native/adapter.go`<br>`internal/client/agent/native/target.go`<br>`internal/client/agent/catalog.go`<br>`internal/client/agent/report.go` | — | `test/unit/client/agent/catalog_test.go`<br>`test/unit/client/agent/fixtures/catalog.json` |
| C3 Codex 原生会话适配 | `internal/client/agent/codex/adapter.go`<br>`internal/client/agent/codex/rpc.go`<br>`internal/client/agent/codex/history.go`<br>`internal/client/agent/native/process.go` | — | `test/unit/client/agent/codex_test.go`<br>`test/unit/client/agent/fixtures/codex.json` |
| C4 Pi 分支、RPC 与可恢复归档 | `internal/client/agent/pi/adapter.go`<br>`internal/client/agent/pi/sessions.go`<br>`internal/client/agent/pi/rpc.go`<br>`internal/client/agent/pi/archive.go` | — | `test/unit/client/agent/pi_test.go`<br>`test/unit/client/agent/fixtures/pi.json` |
| C5 轮询、租约与事件确认 | `internal/client/agent/runner.go`<br>`internal/client/agent/lease.go`<br>`internal/client/agent/outbox.go`<br>`internal/client/agent/native/history.go` | — | `test/unit/client/agent/runner_test.go`<br>`test/unit/client/agent/fixtures/replay.json` |
| C6 后台运行与本机控制 | `cmd/client/agent.go`<br>`internal/client/agent/daemon.go`<br>`internal/client/agent/state.go` | `cmd/client/root.go` | `test/e2e/clientcmd/agent_test.go`<br>`test/e2e/clientcmd/fixtures/requests/register.json` |

路径均相对工作树根目录。下文用断言伪代码给出测试输入和期望，命令在根目录执行。每项最后核对本行文件与 `rtk git status --short`、`rtk git diff --check`，含新增文件。提交信息仅划分改动范围，获得用户提交授权后才可提交。

### C1　设备身份与出站请求

**文件**　上表 C1 行。device.go 读写本机身份，agent_transport.go 处理地址、超时、错误，agent.go 暴露具体操作。

**接口**　使用 `config.Store.Load(ctx) (config.Config, error)`、`atomicfile.Write(path, data, perm) error`、A1 路径常量。提供 `agent.LoadDevice(root string) ([32]byte, error)`、`api.NewAgentClient(host, key string, device [32]byte) (*api.AgentClient, error)`。五种方法按 `Poll(ctx context.Context, in wire.PollInput) (wire.PollResult, error)` 同型命名为 Register、Report、Poll、Event、Offline。

- 在本行测试文件编写 `TestAgentTransport`。

```text
assert len(deviceBytes) == 32 && tokenAfterRestart == firstToken
assert dir.mode == 0700 && device.mode == 0600 && symlink.read == rejected
assert poll.timeout == 25s && ordinary.timeout == 5s && deviceHeader == rawBase64Url(token)
assert http200(error=10009).success == false && redirectedHost.received == 0
assert nonLoopbackHTTP.rejected && unauthenticated.retry == false
```

- 运行 `rtk go test -count=1 -run '^TestAgentTransport$' ./test/unit/client/agent/`，预期尚无设备读取与 Agent 客户端。
- 在持锁的私有目录内生成随机 device，已有值严格检查所有权、长度、权限和文件类型，损坏时报错保留原文件。状态写入用同目录原子替换。
- 新增专用客户端，复用现有地址与 Bearer 构造，附 `X-Aris-Device`。仅 HTTPS 或回环 HTTP，禁止跟随重定向。普通 5 秒、poll 25 秒。按 HTTP 状态和顶层 error 分类，拒绝超限或畸形响应。
- 重跑 `rtk go test -count=1 -run '^TestAgentTransport$' ./test/unit/client/agent/`，预期通过，两类超时和设备凭据均相互隔离。
- 核对变更范围。建议提交信息为 `feat(cli): 添加设备身份和控制面客户端`。

### C2　目录映射与清单发布

**文件**　上表 C2 行。native 包保存本地句柄，catalog.go 做解析与重验，report.go 按工具独立发布。

**接口**　使用 C1 的 Report 与 A1 的 wire.TaskInput。提供 `native.Adapter.Scan(ctx context.Context, cwd string) (native.Snapshot, error)`、`Run(ctx context.Context, target native.Target, in wire.TaskInput, emit func(wire.Event) error) error`。`(*agent.Catalog).Resolve(in wire.TaskInput) (native.Target, error)`。

- 在本行测试文件编写 `TestAgentCatalog`。

```text
assert id(codex,"/a/repo") != id(pi,"/a/repo") != id(pi,"/b/repo")
assert id(beforeRename) == id(afterRestart) && scan(startCwdOnly).workspaces == 1
assert replacedDir.write == target_changed && missingCwd.safeCapabilities == [history]
assert report.pages.every(encodedBytes <= 262144) && report.contains(prompt | nativeFile) == false
assert staleGeneration.publish == false && degradedCodex.keepsLast && readyPi.published
```

- 运行 `rtk go test -count=1 -run '^TestAgentCatalog$' ./test/unit/client/agent/`，预期缺少映射与上报实现。
- 定义 Snapshot、Target、Adapter 和 Emit。只保存本机确认过的原生 ID、可执行路径、目录和文件身份。对工具名、规范目录、原生 ID 依次用长度前缀编码，按设计第 3 节分两步生成 SHA-256 十六进制 ID。
- 执行前在 `Resolve` 重验完整元组、能力、占用和文件身份，拒绝任何额外路径、参数或未知操作。无标题使用「未命名会话」加短 ID。识别不到可靠写入能力时仅保留能验证的读操作。
- 启动即扫，之后每 60 秒及任务完成后重扫。按工具固定 baseRevision、递增 generation，单工具串行，按实际编码长度分页。超过 128 页或 16 MiB 上报 degraded。写操作使旧扫描失效，等新 poll 的 revision 后从头扫描。
- 重跑 `rtk go test -count=1 -run '^TestAgentCatalog$' ./test/unit/client/agent/`，预期通过，名称变化不影响身份且部分失败不会清空快照。
- 核对变更范围。建议提交信息为 `feat(cli): 建立可复核的本机会话索引`。

### C3　Codex 原生会话适配

**文件**　上表 C3 行。process.go 只处理固定程序、管道和回收。rpc.go 关联请求与通知，history.go 转换可见历史，adapter.go 调用原生操作。

**接口**　使用 C2 的 Adapter、Target、Emit。提供 `codex.New(binary string) native.Adapter` 和 `native.Start(ctx context.Context, binary, cwd string, args []string) (*exec.Cmd, io.WriteCloser, io.ReadCloser, error)`，只允许适配器传入固定的调用参数及复核过的本地句柄。

- 在本行测试文件编写 `TestCodexNativeSession`。

```text
assert initialize.before(threadList) && list.modelProviders == [] && allCursorsRead
assert foreignProvider.capabilities == [history] && history.reversePage == [older,newer]
assert send.calls == [resume,readHistory,turnStart] && resumedID == originalID
assert deltas("重","连", completed="重连完成", foreign="x") == "重连完成"
assert rename.readback == "新名" && archive.active == false && approval.result == approval_required
assert stop.sent == turnInterrupt && turnFailed.doneCount == 0
```

- 运行 `rtk go test -count=1 -run '^TestCodexNativeSession$' ./test/unit/client/agent/`，预期还没有 Codex 适配器。
- 用独占的 `codex app-server` 标准流实现 initialize / initialized、请求 ID 关联和有界分行。按 threadId、turnId、itemId 过滤通知。拒绝权限请求，协议不兼容时关闭对应能力。
- 分页调用 `thread/list`，传空 modelProviders，过滤归档与内部子线程。用 `thread/read` 和 `thread/turns/list` full 模式读取可见文本，稳定 ID 取 turn 与 item。只给验证过的版本开 includeTurns 回退。
- 新建使用 thread/start，继续使用 thread/resume 并复核 cwd。发出输入前固定历史，单次 turn/start。增量后仅补完整文本缺失后缀，以 turn/completed 和可持久读取为成功依据，取消发送 turn/interrupt。
- 用 thread/name/set 改名并回读，thread/archive 后检查活动清单。按第 4.3 节发出事件，禁止直接写 Codex 数据库。
- 重跑 `rtk go test -count=1 -run '^TestCodexNativeSession$' ./test/unit/client/agent/`，预期通过，每轮只有一次 turn/start 和一个终态。
- 核对变更范围。建议提交信息为 `feat(cli): 接入 Codex 原生会话`。

### C4　Pi 分支、RPC 与可恢复归档

**文件**　上表 C4 行。sessions.go 读 JSONL 与分支，rpc.go 处理进程交互，archive.go 移动原文件，adapter.go 发布能力和事件。

**接口**　使用 C2 的 Adapter、C3 的受控进程管道。提供 `pi.New(binary, sessionRoot string) native.Adapter`。

- 在本行测试文件编写 `TestPiNativeSession`。

```text
assert chain(a <- b, a <- c).visible == [a,c] && before(b) == history_changed
assert read(halfLastLine).last == lastComplete && indexedSymlinks == 0
assert promptAccepted.done == false && agentEnd(retry=true).done == false
assert settled(persisted=true).done && !settled(persisted=false).done
assert rename.result == lastSessionInfo.name && abort.sentOnce
assert archive(collision | crossDevice | fileChanged).originalIntact
moved = archive(ok)
assert moved.restorable && moved.insideActiveRoot == false
```

- 运行 `rtk go test -count=1 -run '^TestPiNativeSession$' ./test/unit/client/agent/`，预期尚无 Pi 适配器。
- 按 PI_CODING_AGENT_SESSION_DIR、PI_CODING_AGENT_DIR 下的 sessions、默认目录顺序确定根。仅读普通 JSONL，来自 session 头的 id、cwd 和最后有效 session_info.name。丢弃未完成末行，损坏或歧义文件禁止写入。
- 从当前叶沿 parentId 回溯，仅展示当前分支的用户和助手文本，entry ID 跨页稳定。收到失效锚点返回 history_changed。
- 用 `pi --mode rpc` 和已登记的 `--session` 文件，get_state 核对身份。prompt 只发一次，聚合 text_delta。agent_settled 后检查错误与落盘，再完成。改名后核对 get_state 和文件。取消发送 abort。
- 归档前关闭自有写入进程，再核对类型、归属和文件身份。在同一文件系统的私有目录保留相对位置，使用平台支持的原子禁止覆盖移动。跨盘、重名、忙碌或能力缺失时保留原件并报告失败。
- 重跑 `rtk go test -count=1 -run '^TestPiNativeSession$' ./test/unit/client/agent/`，预期通过，旧分支不可见且归档不覆盖或丢失原件。
- 核对变更范围。建议提交信息为 `feat(cli): 接入 Pi 原生会话与归档`。

### C5　轮询、租约与事件确认

**文件**　上表 C5 行。runner.go 分配本地任务，lease.go 管理截止时间，outbox.go 逐批确认，history.go 统一历史上限与游标作用域。

**接口**　使用 C1 的 Poll/Event、C2 的 Resolve 和 C3/C4 的 Run。提供 `(*agent.Runner).Run(ctx context.Context) error`、`(*agent.Outbox).Emit(event wire.Event) error`。

- 在本行测试文件编写 `TestAgentRunner`。

```text
assert lostPoll.retryId == p1 && executed(r01) == 1 && running <= 2
assert heartbeatAtCapacity == {capacity:0, every:15s}
assert deadline(sent=0, remainingMs=60000) == 55s && lateReply(56s).starts == 0
assert missingLease.cancelsNow && eventAck.extendsLocalDeadline == false
assert lostAck(4).resent == originalBatch && ack(4).unconfirmed == [5]
assert offline.unconfirmedBytes <= 1048576 && history.limit == [50,131072]
assert restart.reissuedPrompts == 0 && configRemovedFallback.starts == 0
assert afterAck(taskFinished).bodyBytes == 0 && localHistory(longUTF8).validUTF8
```

- 运行 `rtk go test -count=1 -run '^TestAgentRunner$' ./test/unit/client/agent/`，预期没有可测试的调度与上报循环。
- 仅挂一个 poll，响应丢失保持 pollId。并行最多 2 个不同会话，运行期间持续去重，完成后至少记忆 120 秒。满载每 15 秒报告活动任务。每次领取、执行前重新校验原配置文件来源、地址、Key 和本机目标，禁止旧配置回退后继续接单。
- 以发出请求时的单调时钟加 remainingMs 减 5 秒作为本地截止时间。只允许 poll 续期。缺失、迟到、认证丢失或批次失效时停止相关进程。瞬时失败按 1、2、4、8、15 秒上限加抖动重试。
- 按任务从 1 编号，50 毫秒内合批，终态立即发送。单批至多 64 条、256 KiB，一批在途。按 ackSeq 释放，冲突时从未确认首条逐条核对，持续冲突只中断，不重跑。缓存至多 1 MiB，背压失败时停止。
- 两个适配器共用历史分页，最多 50 条且不超过 128 KiB。只在 UTF-8 边界拆分，超长历史明确提示。before 绑定设备、工具、目录、会话、分支与锚点。无稳定原生 ID 时关闭翻页。
- 重跑 `rtk go test -count=1 -run '^TestAgentRunner$' ./test/unit/client/agent/`，预期通过，回执丢失只重传控制请求或原事件。
- 核对变更范围。建议提交信息为 `feat(cli): 按租约调度并确认连续事件`。

### C6　后台运行与本机控制

**文件**　上表 C6 行。agent.go 只定义命令及用户提示，daemon.go 管理父子进程，state.go 管理锁、状态与停止标志。

**接口**　使用 C1–C5、`executable.Path() (string, error)` 与 `newRootCommand() *cobra.Command`。提供 `newAgentCommand() *cobra.Command`、`agent.Start(ctx context.Context, cwd, version string) (agent.Status, error)`、`agent.ReadStatus(ctx context.Context) (agent.Status, error)`、`agent.Stop(ctx context.Context) error`。

- 在本行测试文件编写 `TestAgentDaemon`。

```text
assert startTwice().live == 1 && closeParentTTY().heartbeatContinues
assert failRegister().live == 0 && startupTimeout(10s).live == 0
assert stalePID.unrelatedAlive && stop(oldBoot).activeBootUnchanged
assert status.offline.localAlive && status.serialized.containsSensitiveData == false
assert changeKey().newHostRequests == 0 && stopTwice().success && nativeFiles.intact
assert existingStatusJSON.unchanged && init.spawnCount == 0
```

- 运行 `rtk go test -count=1 -run '^TestAgentDaemon$' ./test/e2e/clientcmd/`，预期真实二进制尚无 agent 命令。
- 按已确认命令范围在 root.AddCommand 注册 agent。复用 `aris init` 配置，显示 CLI 设计第 1 节的地址、工具、账号权限和停止提示。无工具可启动，未初始化不给出成功结果。
- 用当前二进制自启动，内部标记配套专用就绪管道，独立会话、脱离终端。子进程持 daemon.lock 后注册、原子写 status.json，成功才通知父进程。10 秒超时或失败只终止并回收自己创建的子进程。
- 检查本机锁与 status 区分本地存活和服务端连通。独立监听当前 bootId 的停止标记和终止信号，先停止领取，取消所属任务，再尝试事件与 offline，回收子进程组后释放锁。
- 重跑 `rtk go test -count=1 -run '^TestAgentDaemon$' ./test/e2e/clientcmd/`，预期通过，终端关闭、重复启动、鉴权失败、残留状态及重复停止均安全。
- 核对变更范围。建议提交信息为 `feat(cli): 提供 Agent 后台启动与本机管理`。

## 出口检查

- `rtk go test -race -count=1 ./test/unit/client/agent/ ./test/unit/clientcmd/ ./test/e2e/clientcmd/` 全绿。补测 `rtk go test -count=1 ./test/unit/client/...`，确保普通客户端未改变。
- `rtk make build-client-all` 生成四个平台的客户端，`rtk go list -deps ./cmd/client` 中无服务端数据库、Web embed 或 Fx 装配。
- 分别记录 macOS、Linux 上的锁与进程行为，以及两个工具实测版本的可用能力。只有交叉编译记录的平台标明尚未实机验证。
