# Agent 连接 · API 与共享协议实施计划

> **实施记录**　A1–A6 已接入 [API 路由](../../../internal/router/agent.go)，覆盖登记、上报、领取、事件确认、订阅与离线。下文保留实施前的分工、接口草案与测试步骤。实际协议见[接口与状态机](../specs/2026-12-24-agent-connections-flows.md)，可复现的验证步骤和实测范围见[三端联调](../../../test/e2e/agent_connection/README.md)。

**目标**　以用户和设备为边界，让不同 API 副本安全接收任务、分派一次并从指定序号回放。

**架构**　CLI 通过 API Key 和设备凭证出站，Web 使用 JWT。Huma 负责绑定，应用层校验目标，Redis 存储清单、租约和事件。命令与查询使用同一份共享状态。

**技术栈**　Go 1.25.1、Fiber v3、Huma v2、Fx、Sonic、go-redis/v9、Redis Streams。

**设计依据**　[对应设计](../specs/2026-12-23-agent-connections-api-design.md) · [实施顺序与联合验收](2026-12-24-agent-connections.md)

**跨端索引**　[11 个新增接口](../specs/2026-12-24-agent-connections-flows.md#1-接口总表) · [5 条调用链路](../specs/2026-12-24-agent-connections-flows.md#2-机器接入) · [6 张状态图](../specs/2026-12-24-agent-connections-flows.md#6-状态机) · [异常与重试](../specs/2026-12-24-agent-connections-flows.md#7-失败与重试)

## 新增接口与实现位置

拟新增 **11 个端点**。A1 负责协议，A2–A5 负责具体操作，A6 将以下全部接口接入各自的鉴权分组。表中方法名是实现约定，尚未注册到生产服务。

| 调用方 | 方法与完整路径 | 客户端方法 | API 存储操作与职责 | 计划 |
| --- | --- | --- | --- | --- |
| CLI | `POST /api/cli/v1/agent/register` | `Register` | `Register` · 登记或续认同次启动，绑定设备与 Key | A2 |
| CLI | `POST /api/cli/v1/agent/report` | `Report` | `Report` · 暂存一页，完整校验后切换对应工具的清单 | A2 |
| CLI | `POST /api/cli/v1/agent/poll` | `Poll` | `Poll` · 原子领取至多一项，分别续机器和任务租约 | A3 |
| CLI | `POST /api/cli/v1/agent/event` | `Event` | `Append` · 确认连续事件，终态释放占用并更新会话视图 | A4 |
| CLI | `POST /api/cli/v1/agent/offline` | `Offline` | `Offline` · 仅关闭当前批次，结算遗留任务 | A3 |
| Web | `GET /api/web/v1/agent/machine/list` | `listAgentMachines` | `Machines` · 获取当前用户的设备、工具状态和活动任务 | A2 |
| Web | `GET /api/web/v1/agent/catalog` | `getAgentCatalog` | `Catalog` · 只读指定版本的一页目录和会话元数据 | A2 |
| Web | `POST /api/web/v1/agent/task` | `submitAgentTask` | `Submit` · 校验目标、去重、占用、入队 | A3 |
| Web | `GET /api/web/v1/agent/task` | `getAgentTask` | `Task` · 按任务 ID 查状态、lastSeq 和失败原因 | A5 |
| Web | `GET /api/web/v1/agent/task/latest` | `getLatestAgentTask` | `Latest` · 定位最近一次 send 或已绑定的 create | A5 |
| Web | `GET /api/web/v1/agent/task/stream` | `streamAgentTask` | `Read` · 依次传输 seq 大于 after 的存量与后续事件 | A5 |

Web 在 `POST /api/web/v1/agent/task` 中用 `action` 区分 history、create、send、rename、archive。API 通过 CLI 的 poll 响应交付任务。CLI 通过 event 上报，Web 用 task/stream 消费结果。

## 全局约束

- 按总计划执行 Go 前置检查。CLI 共享类型不引入服务端 DTO、数据库、Fx 或 Web 资源。时间使用 `time.Time`，对外 UTC RFC 3339。
- 协议版本 1。所有者只取鉴权上下文，管理员也只见自己。原生会话与网关 Session、分享和流量分类分离。
- Redis 键统一使用 `aris:agent:{u:<userId>}:`。原子脚本仅操作同槽键，先检查整批再写入。过期判定使用 Redis 时间。Redis 不可用时拒绝新任务。
- `/api/cli/v1/agent` 与 `/api/web/v1/agent` 返回直接对象。保留已有错误信封和 HTTP 401 约定。日志不得包含密钥、标题、目录、正文或工具参数。
- 单测用可控时钟。涉及 Lua、TTL、阻塞读取或并发切换的验证使用隔离的真实 Redis。业务测试数据以设计中的 r01 等作别名，实际请求用有效 UUID 和完整 ID。

## 评审重点

1. A1、A3　把合法会话和另一个目录拼在一起，以及藏在 JSON 中的路径，都不能变成可执行请求。
2. A2、A4　第一页成功后改名或归档，滞后的最后一页不得还原旧标题和旧会话。
3. A3　poll 回包丢失或旧批次迟到不能重复启动。机器还在线也要能终止漏报的单项任务。
4. A4　混合重复和冲突事件的整批请求不能留下部分写入，归档后已打开的读者也不能再取得正文。
5. A5、A6　管理员持有其他用户的 ID、JWT 到期和断开的流必须在正确的边界停止读取。

---

## 依赖约定

A1 定义 `internal/common/agentwire` 下的具体协议结构，本文用 `wire` 指代该包。CLI 的 `Register / Report / Poll / Event / Offline` 五个动作分别使用 `<动作>Input` 和 `<动作>Result`。Web 使用 `MachineList、CatalogQuery、CatalogPage、TaskInput、TaskSummary、TaskResult、Target、StreamQuery`。`TaskResult.task` 允许 latest 查询返回 null。`Event` 是单条上行事件，`StreamEvent` 增加 taskId。`TaskInput` 同时用于下行交付。字段表、可空性与限制见 API 设计第 2–4 节。

A2–A5 在 `port.Store` 上逐步增加下文列出的方法，由 `cache.AgentStore` 实现。方法首参为 `ctx context.Context`，下面的 `actor` 为 `port.Actor`，只含受信的 userId、apiKeyId、machineId。应用层负责参数和身份校验，存储层在写入时重新检查可变条件。测试通过端口和真实存储验证，不导出内部脚本。

## 文件与职责

| 任务 | 创建 | 修改 | 测试 |
| --- | --- | --- | --- |
| A1 共享消息与输入校验 | `internal/common/agentwire/catalog.go`<br>`internal/common/agentwire/task.go`<br>`internal/common/agentwire/event.go`<br>`internal/common/enum/agent.go`<br>`internal/dto/agent.go`<br>`internal/application/agentconnection/command/validate.go` | `internal/common/constant/route.go`<br>`internal/common/constant/arisclient.go` | `test/unit/agent_connection/protocol_test.go`<br>`test/unit/agent_connection/fixtures/protocol.json` |
| A2 注册与快照发布 | `internal/application/agentconnection/port/store.go`<br>`internal/application/agentconnection/command/catalog.go`<br>`internal/application/agentconnection/query/catalog.go`<br>`internal/infrastructure/cache/agent_store.go`<br>`internal/infrastructure/cache/agent_catalog.go`<br>`internal/infrastructure/cache/agent_catalog.lua` | `internal/common/constant/string.go`<br>`internal/common/constant/rediskey.go` | `test/e2e/agent_connection/catalog_test.go`<br>`test/e2e/agent_connection/redis_test.go`<br>`test/e2e/agent_connection/fixtures/requests/catalog.json` |
| A3 提交、领取与失效结算 | `internal/application/agentconnection/command/dispatch.go`<br>`internal/infrastructure/cache/agent_dispatch.go`<br>`internal/infrastructure/cache/agent_submit.lua`<br>`internal/infrastructure/cache/agent_poll.lua`<br>`internal/infrastructure/cache/agent_expire.lua` | `internal/application/agentconnection/port/store.go`<br>`internal/infrastructure/cache/agent_catalog.go` | `test/e2e/agent_connection/dispatch_test.go`<br>`test/e2e/agent_connection/fixtures/requests/send.json` |
| A4 事件确认与原生操作结果 | `internal/application/agentconnection/command/event.go`<br>`internal/infrastructure/cache/agent_event.go`<br>`internal/infrastructure/cache/agent_event.lua` | `internal/application/agentconnection/port/store.go`<br>`internal/infrastructure/cache/agent_catalog.go`<br>`internal/infrastructure/cache/agent_expire.lua` | `test/e2e/agent_connection/event_test.go`<br>`test/e2e/agent_connection/fixtures/requests/events.json` |
| A5 摘要与有序回放 | `internal/application/agentconnection/query/task.go`<br>`internal/application/agentconnection/query/stream.go`<br>`internal/infrastructure/cache/agent_replay.go` | `internal/application/agentconnection/port/store.go` | `test/e2e/agent_connection/replay_test.go` |
| A6 挂载控制面与流式路由 | `internal/handler/agent.go`<br>`internal/router/agent.go` | `internal/middleware/apikey.go`<br>`internal/router/cli.go`<br>`internal/router/webapi.go`<br>`internal/router/router.go`<br>`internal/bootstrap/router.go`<br>`internal/bootstrap/modules/application.go`<br>`internal/bootstrap/modules/handler.go`<br>`internal/bootstrap/modules/repository.go` | `test/e2e/agent_connection/http_test.go`<br>`test/e2e/agent_connection/fixtures/requests/register.json` |

路径均相对工作树根目录。下文用断言伪代码给出测试输入和期望，命令在根目录执行。每项最后核对本行文件与 `rtk git status --short`、`rtk git diff --check`，含新增文件。提交信息仅划分改动范围，获得用户提交授权后才可提交。

### A1　共享消息与输入校验

**文件**　上表 A1 行。三个协议文件分别定义设备与清单、任务与轮询、上报与回放。DTO 只负责 Huma 外层。

**接口**　使用 设计第 2、3、4 节的字段表和 `CLIAPIPrefix`。提供 `command.ValidateTask(ctx context.Context, in wire.TaskInput) error` 和共享类型。

- 在本行测试文件编写 `TestAgentProtocol`。

```text
assert decode(encode(pollResponse)).task == sendInput
assert validate(send(text="  x\n")) == ok && decode(encode(send(text="  x\n"))).text == "  x\n"
assert validate(textBytes=65536) == ok && validate(textBytes=65537) == 10006
assert validate(titleRunes=120) == ok && validate(titleRunes=121) == 10006
assert validate(blank | controlTitle | badUUID | archiveWithText | createWithSession) == 10006
assert decodeStrict(extraField=path | userId | shell | env | providerKey) == 10006
```

- 运行 `rtk go test -count=1 -run '^TestAgentProtocol$' ./test/unit/agent_connection/`，预期协议包尚未定义，测试编译失败。
- 在 `route.go` 定义 agent 组和相对路由，在 `arisclient.go` 从前缀与相对路径派生 CLI 绝对路径。枚举集中定义 5 个动作、5 个任务状态、7 种事件与设计第 7 节的 reason。
- 在 `agentwire` 定义上述类型。用 `dto/agent.go` 包装 Body、query、header 与 CommonRsp，保留 null、缺省与空数组的区别。上行 JSON 严格拒绝未授权字段。
- 在 `validate.go` 按动作白名单检查 UUID v4、目标元组的必填字段、正文 UTF-8 字节数和标题修剪后的字符数。history 独占 before。A3 再验证目标确实存在。
- 重跑 `rtk go test -count=1 -run '^TestAgentProtocol$' ./test/unit/agent_connection/`，预期通过，协议往返一致且保留用户缩进。
- 核对变更范围。建议提交信息为 `feat(agent): 定义设备与会话任务协议`。

### A2　注册与快照发布

**文件**　上表 A2 行。store.go 定义端口。catalog.go 校验与查询。agent_store.go 构造 Redis 存储，agent_catalog.go 处理暂存与索引，内嵌 Lua 切换指针。

**接口**　使用 A1 与 `*redis.Client`。提供 `cache.NewAgentStore(client *redis.Client) *cache.AgentStore`，端口 `Register(ctx, actor, wire.RegisterInput) (wire.RegisterResult, error)`、`Report(ctx, actor, wire.ReportInput) (wire.ReportResult, error)`、`Machines(ctx, actor) (wire.MachineList, error)`、`Catalog(ctx, actor, wire.CatalogQuery) (wire.CatalogPage, error)`。

- 在本行测试文件编写 `TestAgentCatalog`。

```text
assert register(b1, key1).machineId == register(b1, key1).machineId
assert register(b2, sameDeviceOnline) == 10009 && report(b1, key2) == rejected
assert report(g7, part=0, parts=2, baseRevision=12).committed == false
assert repeatSamePage.nextPart == 1 && conflictingPage == 10009 && visible == g6
assert report(g7, part=1, currentRevision=13) == 10009 && visible == g6
assert complete(g8, crossPageWorkspace).committed && repeatFinalPage.committed
assert catalog(oldId) == 10009 && report(degraded).keeps(g8) && report(readyEmpty).count == 0
assert report(duplicateId | missingParent | unknownCapability | 129pages | over16MiB).published == false
```

- 运行 `rtk go test -count=1 -run '^TestAgentCatalog$' ./test/e2e/agent_connection/`，预期缺少存储构造函数和快照实现。
- 在 `redis_test.go` 为测试启动临时 redis-server，绑定回环随机端口并关闭持久化。用就绪探测、超时和 t.Cleanup 管理，严禁连接默认或共享实例。测试按键注入旧时间与 revision。
- 在 `agent_store.go` 和 `command/catalog.go` 注册机器与 bootId、绑定 Key。拒绝活动批次抢占。同批次重试只更新心跳。机器 TTL 7 天，60 秒判离线，旧批次清单只读。
- 在 `agent_catalog.go` 逐页暂存和校验，每页最多 256 KiB、共 128 页且合计至多 16 MiB。按页内容摘要识别重复。应用层完整核对跨页引用与计数，构建不可变索引。
- 在 `agent_catalog.lua` 原子复核批次、版本、baseRevision、generation 及完整性再发布。暂存和被替换版本留 5 分钟。missing 与 degraded 仅允许单页空列表，保留上次成功版本并停止接单。
- 在 `query/catalog.go` 只列当前用户记录，剪除过期索引。每次取页检查可见 catalogId，过滤内部字段，拒绝混读。
- 重跑 `rtk go test -count=1 -run '^TestAgentCatalog$' ./test/e2e/agent_connection/`，预期通过，其他工具和上次完整清单不受失败扫描影响。
- 核对变更范围。建议提交信息为 `feat(agent): 按设备批次原子发布工具清单`。

### A3　提交、领取与失效结算

**文件**　上表 A3 行。dispatch.go 负责动作准入。三个脚本分别负责入队、领取和超时释放。接替旧批次前复用结算逻辑。

**接口**　使用 A1 校验和 A2 的当前清单与索引。提供 `Submit(ctx, actor, wire.TaskInput) (wire.TaskSummary, error)`、`Poll(ctx, actor, wire.PollInput) (wire.PollResult, error)`、`Offline(ctx, actor, wire.OfflineInput) (wire.OfflineResult, error)`。

- 在本行测试文件编写 `TestAgentDispatch`。

```text
assert concurrentSubmit(r01, r01).queued == 1 && submit(r01, changedText) == 10004
assert submit(wrongWorkspace | otherOwner) == 10003 && submit(busy | readOnlyWrite) == 10009
assert submit(distinctTargets=17).accepted == 16 && poll(capacity=0).task == null
assert poll(p1).task == retry(p1).task && concurrentPoll(p2,p3).running <= 2
assert advance(61s, keepMachineOnly).state(r01) == interrupted && retry(p1).task == null
assert expireQueued(61s).reason == queue_timeout && lateOffline(b0).touches(b1) == false
assert submit(identicalR01, offline).taskId == r01 && dispatchCount(r01) == 1
```

- 运行 `rtk go test -count=1 -run '^TestAgentDispatch$' ./test/e2e/agent_connection/`，预期缺少提交和领取方法。
- 在 `agent_submit.lua` 先查用户内同 ID 输入摘要，命中直接返回原回执。检查清单组合、在线、目录可用、工具与会话能力交集及 busy。写入记录、互斥、活动索引和队列，send 同时写 latest。history 也持会话锁。
- 在 `agent_poll.lua` 先结算再续约，校验设备、密钥和启动批次，最多交付一项。记录 pollId 结果 120 秒，重试只重算有效租约。空位等待上限 15 秒，满载仅心跳。
- 在 `agent_expire.lua` 用服务器时间处理排队和运行各 60 秒期限。超时只写一个 error，按锁持有者释放。轮询、下线、接替、提交与读取都调用结算，单机至多处理 16 项，运行项禁止重派。
- 重跑 `rtk go test -count=1 -run '^TestAgentDispatch$' ./test/e2e/agent_connection/`，预期通过，旧批次、重复请求、同会话竞争和机器/任务独立过期均被覆盖。
- 核对变更范围。建议提交信息为 `feat(agent): 约束领取与任务租约`。

### A4　事件确认与原生操作结果

**文件**　上表 A4 行。event.go 校验事件形态，agent_event.go 计算预算和摘要，agent_event.lua 负责状态迁移及清单变更。

**接口**　使用 A3 的任务锁、当前批次与任务租约。提供 `Append(ctx, actor, wire.EventInput) (wire.EventResult, error)`。

- 在本行测试文件编写 `TestAgentAppend`。

```text
assert append([1,2,3]).ackSeq == 3 && append([3,4]).ackSeq == 4
assert append([4changed,5]) == 10009 && append([5,7]) == 10009 && lastSeq == 4
assert race(done, expire).terminalCount == 1 && append(afterTerminal) == 10009
assert batch(65 | over256KiB).rejected && history(51 | over128KiB).rejected
assert over(8388608 bytes | 16384 records).terminal == output_limit
assert create.bound.locks(s01) && rename.done.title == "新名" && revisionDelta(rename) == 1
assert archive.done.removes(s01) && visibleBodyCount(s01) == 0 && archiveReceipt.text == absent
assert afterRename.publish(scanStartedBeforeRename) == 10009 && visibleTitle == "新名"
assert afterArchive.publish(scanStartedBeforeArchive) == 10009 && !visible(s01)
```

- 运行 `rtk go test -count=1 -run '^TestAgentAppend$' ./test/e2e/agent_connection/`，预期没有连续事件确认与终态处理。
- 按设计第 4.1 节逐动作限制事件，拒绝非本批次、错 sessionId、无绑定的 create 成功和越权工具字段。先校验整个批次的序号及重复内容摘要再写入，避免脚本中途失败留下半批。
- 将事件追加到 `events:<r>`，ID 为 `<seq>-0`。续任务、锁与关联索引，返回连续 ackSeq。8 MiB 或 16,384 条之外独留终态空间。按用户核算保留中的字节，预算不足拒绝新提交，禁止驱逐活动任务。
- bound 时原子加会话锁、关联 sessionTasks、更新 latest。写动作 done 时递增该工具 revision，更新可见覆盖项和 catalogId，A2 成功重扫后移除覆盖。归档先禁读并移除 latest，再分批删除旧正文。
- 统一成功、失败和超时清理。删除待投递内容，history 保留 10 分钟，其他终态及对应 latest 保留 24 小时。保持最终批次幂等，释放互斥时检查任务 ID。
- 重跑 `rtk go test -count=1 -run '^TestAgentAppend$' ./test/e2e/agent_connection/`，预期通过，重试无重复、越限有终态且归档回执不含正文。
- 核对变更范围。建议提交信息为 `feat(agent): 原子确认事件和会话变更`。

### A5　摘要与有序回放

**文件**　上表 A5 行。task.go 处理目标与归属，stream.go 管理读者生命周期，agent_replay.go 执行有界 XREAD。

**接口**　使用 A4 的 Stream、latest 和会话访问标记。提供 `Task(ctx, actor, id string) (wire.TaskSummary, error)`、`Latest(ctx, actor, wire.Target) (*wire.TaskSummary, error)`、`Read(ctx, actor, wire.StreamQuery) ([]wire.StreamEvent, error)`。

- 在本行测试文件编写 `TestAgentReplay`。

```text
assert replay(after=3).seq == [4,5] && replay(after=5).empty
assert replay(after=-1 | 6).error == 10006 && otherOwner.admin.read == 10003
assert latest(offline, r02, interveningHistory) == r02 && expire(r02).latest == null
assert archiveDuringWait().nextBody == absent && subscribeArchived().error == 10003
assert cancelReader().blockedReads == 0 && task.state == running
assert idle(10s).nextLine == LF && idle(60s).closed && task.state == running
```

- 运行 `rtk go test -count=1 -run '^TestAgentReplay$' ./test/e2e/agent_connection/`，预期还不能按游标读取事件。
- 在 `task.go` 查当前用户和完整目标。latest 缺失或过期返回 null，不回退。按 ID 查旧正文前检查归档标记，保留无正文的归档回执。
- 在 `agent_replay.go` 从 `after-0` 位置有界读取，握手前检查 0 ≤ after ≤ lastSeq。等待前后复核用户、可读标记和终态。回放和实时读取使用同一个游标。
- 在 `stream.go` 限制并发读者和等待连接数，释放取消、超时及失败读者。空闲 10 秒写空行，60 秒轮转，终态读完立即结束。
- 重跑 `rtk go test -count=1 -run '^TestAgentReplay$' ./test/e2e/agent_connection/`，预期通过，旧读者不能越过归档边界，断开不会撤销正在执行的任务。
- 核对变更范围。建议提交信息为 `feat(agent): 从最后连续序号恢复回放`。

### A6　挂载控制面与流式路由

**文件**　上表 A6 行。handler 组装身份和 HTTP 输出，router 分区，bootstrap 注册端口、用例和 handler。

**接口**　使用 A1–A5，`APIKeyMiddleware`、`JwtMiddleware`、`response.SendStreamWriter`。提供 `initAgentCLIRouter(group huma.API, h handler.AgentHandler)` 和 `initAgentWebRouter(group huma.API, h handler.AgentHandler)`，共 11 个端点。

- 在本行测试文件编写 `TestAgentHTTP`。

```text
assert cli(validKey, token32).machineId == lowerHex(sha256(rawToken))
assert deny(missingToken | wrongKey | demo | pending | anonymous | JWTonCLI | keyOnWeb)
assert web(adminB, taskOfA).error.code == 10003 && successfulBody.data == absent
assert stream.contentType == "application/x-ndjson" && firstChunk.time < done.time
assert stream.cacheControl == "no-store" && stream.accelBuffering == "no"
assert jwtExpired.reconnectAfter(3).seq == [4,5] && logs.containsAny(secrets, title, text, cwd) == false
assert endpoints(cliPOST=5, webGET=5, webPOST=1) && missingActor.denied
assert registeredAgentMethodPathPairs == planned11MethodPathPairs
```

- 运行 `rtk go test -count=1 -run '^TestAgentHTTP$' ./test/e2e/agent_connection/`，预期新路由不存在或测试请求返回 404。
- 从 APIKeyMiddleware 已解析的权限填充 `CtxKeyPermission`。仅在新增分组要求 `PermissionUser`，从上下文取用户和 Key ID。严格解码 `X-Aris-Device` 为 32 字节无填充 base64url 后派生 machineId。
- 在 `cli.go` 的 API Key 分组挂 register、report、poll、event、offline 五个 POST。在 `webapi.go` 的 jwtGroup 挂 GET machine/list、catalog、task、task/latest、task/stream 和 POST task。保留限流和正确的 Huma 安全方案。
- `handler/agent.go` 返回直接对象或顶层 error。流握手前检查参数，禁止缓存、压缩及缓冲。复制必要上下文值，逐批写 LF 并 Flush，JWT 过期、写失败或排空只关闭读者。禁止写入原始业务参数，记录分发延迟、超时原因与回放量。
- 把 AgentHandler 接入 `routeParams` 和 `APIRouterDependencies`，Fx 装配完整依赖。运行 `rtk go test -count=1 ./test/unit/bootstrap/ ./test/unit/dependency_injection/ ./test/unit/biz_error/ ./test/e2e/apikey_auth_status/ ./test/e2e/client_models/`，期望全部通过。
- 重跑 `rtk go test -count=1 -run '^TestAgentHTTP$' ./test/e2e/agent_connection/`，预期通过，两类身份互斥、首包及时、鉴权失败无敏感数据。
- 核对变更范围。建议提交信息为 `feat(agent): 接入受限的 CLI 与 Web 接口`。

## 出口检查

- `rtk go test -race -count=1 ./test/unit/agent_connection/ ./test/e2e/agent_connection/` 全绿，无数据竞争或未释放的读者。
- `rtk make lint` 通过。将 A1 的成功和失败样本交给 CLI、Web 两端验证，按总计划联合验收。
