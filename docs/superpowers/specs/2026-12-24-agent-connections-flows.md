# Agent 连接 · 接口、调用时序与状态机

**协议 v1** · [服务端路由](../../../internal/router/agent.go) 注册了 **11 个 HTTP 端点**，按方法和路径计数。CLI 调用 5 个，Web 调用 6 个。机器主动请求 API，API 将任务放在轮询响应中交付。只有 CLI 与本机 Codex、Pi 交互。Web 关页只取消订阅。

[接口总表](#1-接口总表) · [机器接入](#2-机器接入) · [打开会话](#3-打开会话) · [生成与变更](#4-生成与变更) · [续传](#5-断网与重新进入) · [状态机](#6-状态机) · [异常处置](#7-失败与重试)

[三端总览](2026-12-23-agent-connections-design.md) · [API 字段与样例](2026-12-23-agent-connections-api-design.md) · [CLI](2026-12-23-agent-connections-cli-design.md) · [Web](2026-12-23-agent-connections-web-design.md) · [联调计划](../plans/2026-12-24-agent-connections.md)

## 1 接口总表

### CLI → API　5 个端点

`Authorization: Bearer <API Key>` 加 `X-Aris-Device`。五个接口都用 JSON Body，都需要当前用户、密钥和设备凭据。`register` 绑定启动批次，此后每次核对 `bootId`。命令 `aris agent status` 只读本地状态。`aris agent stop` 先通知本机进程，由它收尾。

| 方法与完整路径 | 客户端方法与触发时机 | 请求字段 | 成功响应 |
| --- | --- | --- | --- |
| `POST /api/cli/v1/agent/register` | `Register`<br>守护进程持锁后，登记本次启动 | bootId, name, os, arch, version, protocolVersion | machineId, serverTime, heartbeatSeconds, offlineSeconds, catalogRevisions |
| `POST /api/cli/v1/agent/report` | `Report`<br>首次扫描、每 60 秒、操作结束重扫 | bootId, harness, status, version, capabilities, baseRevision, generation, part, parts, workspaces, sessions | generation, nextPart, committed |
| `POST /api/cli/v1/agent/poll` | `Poll`<br>空闲时等任务，满载时每 15 秒心跳，写入成功后用一次零容量心跳刷新清单版本 | bootId, pollId, capacity, activeTaskIds | task 或 null, serverTime, leases, catalogRevisions |
| `POST /api/cli/v1/agent/event` | `Event`<br>产生消息、绑定、工具进度或终态 | bootId, taskId, events[] | ackSeq, state |
| `POST /api/cli/v1/agent/offline` | `Offline`<br>主动停止或身份变更，尽力下线 | bootId | offline=true |

### Web → API　6 个端点

沿用控制台 JWT。GET 使用 query，POST 使用 JSON Body。API 直接返回对象或顶层 `error`，流握手成功后返回逐行 JSON。登录用户和管理员只能访问自己的资源，demo 与 pending 拒绝。所有响应禁止缓存。

| 方法与完整路径 | 客户端方法与触发时机 | 请求字段 | 成功响应 |
| --- | --- | --- | --- |
| `GET /api/web/v1/agent/machine/list` | `listAgentMachines`<br>进入、回前台、动作结束、可见时每 15 秒。新建后操作列表仍为空时再查一次 | 无 | machines[]，含 harnesses、activeTasks |
| `GET /api/web/v1/agent/catalog` | `getAgentCatalog`<br>选择工具、恢复选择、清单版本变化 | machineId, harness, catalogId, part | catalogId, part, parts, workspaces[], sessions[] |
| `POST /api/web/v1/agent/task` | `submitAgentTask`<br>读取历史、新建、发送、改名、归档 | taskId, action, machineId, harness, workspaceId 和动作字段 | task |
| `GET /api/web/v1/agent/task` | `getAgentTask`<br>查提交结果、短操作进度或意外断流 | id | task |
| `GET /api/web/v1/agent/task/latest` | `getLatestAgentTask`<br>没有活动生成时定位本会话最新生成 | machineId, harness, workspaceId, sessionId | task 或 null |
| `GET /api/web/v1/agent/task/stream` | `streamAgentTask`<br>首次订阅、短断网、重开或连接轮转 | id, after（默认 0） | application/x-ndjson |

### 同一个 POST /task 如何区分五种操作

公共字段为 `taskId, action, machineId, harness, workspaceId`。请求不接受本机路径、shell、用户 ID 或任意 RPC 命令。`taskId` 是一次操作的 UUID v4，`sessionId` 指向持久的原生会话。打开目录只读清单，阅读消息才需要任务或回放。

| action | 额外字段 | CLI 对 Codex 的操作 | CLI 对 Pi 的操作 | Web 等待的结果 |
| --- | --- | --- | --- | --- |
| `history` | `sessionId`，可选 `before` | thread/read，按需 thread/turns/list | 读 JSONL 当前分支 | history → done，最多 50 条、128 KiB，无模型调用 |
| `create` | `text`，可选 `title` | thread/start → turn/start | 启动 RPC，get_state → prompt | user 和 bound 顺序可交换，成功前必须绑定 sessionId，随后以 done 结束 |
| `send` | `sessionId, text` | thread/resume → 确认历史 → turn/start | 核对文件和 get_state → prompt | history → user → delta / tool → done |
| `rename` | `sessionId, title` | thread/name/set，回读校验 | set_session_name，核对状态和文件 | done 后改标题，失败保留输入 |
| `archive` | `sessionId` | thread/archive，确认移出活动清单 | 复核文件并移入同盘私有归档目录 | done 后移除会话并阻断旧回放 |

任一动作均可提前以 `error` 结束。`POST /task` 只确认受理，工具执行结果以终态为准。点「新建」只建立本地草稿，首条消息才提交 create。点「删除」并二次确认才提交 archive。

### 请求如何进入服务端

- **CLI**　`api.AgentClient` → `RegisterCLIAPIRoutes` 下的 Agent 子组 → API Key 校验、普通用户权限及设备校验 → `handler.AgentHandler`。
- **Web**　`web/src/lib/api/agent.ts` → `RegisterWebAPIRoutes` 下的 jwtGroup → JWT、限流及普通用户权限 → `handler.AgentHandler`。
- **API 内部**　Huma 绑定 → `agentconnection/command` 或 `query` → `port.Store` → 共享 Redis。`/task/stream` 通过 `response.SendStreamWriter` 按批刷新。完整客户端方法、存储方法和任务编号见 [API 计划](../plans/2026-12-24-agent-connections-api.md)。
- **本机**　守护进程从 `poll` 响应接单 → 用已验证的 ID 查本地映射、重验工作目录和会话 → 原生适配器执行 → `event` 上报。API 不向机器发起入站 HTTP 请求。

下面的图省略两端固定前缀。`r01`、`s01`、`p01` 分别是任务、原生会话、轮询的示例短 ID，实发值按协议生成。虚线表示响应或已建立的流传回数据。

## 2 机器接入

`aris agent start` 等到子进程持锁并注册成功即返回。注册、清单可用与任务运行各有自己的状态。设备刚上线时可以暂时只有机器记录。

```mermaid
sequenceDiagram
    participant U as 本机用户
    participant D as CLI 守护进程
    participant H as Codex 或 Pi
    participant A as API
    participant W as Web
    U->>D: aris agent start，持锁并创建 bootId
    D->>A: POST /register
    A-->>D: machineId、心跳参数、catalogRevisions
    D-->>U: 已连接，正在同步
    par 启动及每 60 秒按工具扫描
        D->>H: 探测版本、能力、工作目录、会话
        H-->>D: 原生元数据
        loop 同一代清单，按 part 顺序
            D->>A: POST /report，带 baseRevision
            A-->>D: nextPart、committed
        end
    and 单个长轮询与任务续期
        D->>A: POST /poll，带 capacity 和 activeTaskIds
        A-->>D: task 或 null、leases、catalogRevisions
    end
    W->>A: GET /machine/list
    A-->>W: machines、harnesses、activeTasks
    W->>A: GET /catalog，带 machineId、harness、catalogId、part
    A-->>W: 同版本目录和会话页
```

每工具独立发布。Web 收齐同一 `catalogId` 才展示，返回 10009 则重查机器列表并从新版本第 0 页开始。`missing` 或 `degraded` 保留上次快照并禁用本机操作。在线且 `ready` 的完整空快照才能清空对应清单。

## 3 打开会话

进入页面先认账号，按任务 ID 核实未决操作。目标是同一台机器、工具、工作目录、原生会话的组合。下图为已选中原生会话的读取路径。

```mermaid
sequenceDiagram
    participant W as Web
    participant A as API
    participant D as CLI
    participant H as 原生会话
    W->>A: GET /machine/list，核对 activeTasks
    A-->>W: 设备与活动任务摘要
    alt 目标有运行中或排队中的生成
        W->>A: GET /task/stream，跟随已有任务
        A-->>W: 生成前历史、本轮提问和回复
    else 目标被历史或管理任务占用
        W->>A: GET /task，等待短操作终态
        A-->>W: 操作状态，结束后再核对目标
    else 没有活动任务
        W->>A: GET /task/latest，按完整目标查询
        A-->>W: 最新生成摘要或 null
        opt 有可回放的任务
            W->>A: GET /task/stream，按任务回放
            A-->>W: 缓存事件与终态
        end
        opt 目标仍有效、在线、空闲且允许读历史
            W->>A: POST /task，action=history
            A-->>W: 历史任务 ID
            D->>A: POST /poll
            A-->>D: history 任务与租约
            D->>H: 只读当前分支
            H-->>D: 稳定消息 ID 和 before
            D->>A: POST /event，history 和 done
            A-->>D: ackSeq
            W->>A: GET /task/stream，读取历史任务
            A-->>W: 原生历史窗口替换已结束回放
        end
    end
```

history 的订阅可在受理后立即建立，也可在完成后回放。翻页沿同一链路携带 `before`。正在生成时不并行拉取包含本轮消息的原生历史。机器离线时只能回放有权访问的缓存。缓存也没有时显示离线提示。

## 4 生成与变更

### 发送一轮消息

```mermaid
sequenceDiagram
    participant W as Web
    participant A as API
    participant R as 共享 Redis
    participant D as CLI
    participant H as Codex 或 Pi
    W->>W: 先记录待核实 taskId=r01
    W->>A: POST /task，send 到 s01
    A->>R: 幂等校验、占用、入队、写 latest
    A-->>W: task r01，queued
    W->>A: GET /task/stream?id=r01&after=0
    D->>A: POST /poll，pollId=p01
    A->>R: 校验批次与目标，原子领取
    A-->>D: r01，running，租约 60000 ms
    D->>H: 复核 s01，固定提问前历史，发起一轮
    H-->>D: 第一个文本片段
    D->>A: POST /event，1 history、2 user、3 delta
    A->>R: 写入事件 1 至 3，更新 lastSeq
    A-->>D: ackSeq=3
    A-->>W: NDJSON 1 至 3，立即刷新
    H-->>D: 后续文本与原生完成确认
    D->>A: POST /event，4 delta、5 done
    A->>R: 追加 4 和 5，释放占用，递增 revision
    A-->>D: ackSeq=5，succeeded
    A-->>W: NDJSON 4 和 5，结束本次订阅
    D->>A: POST /poll，获取最新 revision
    D->>A: POST /report，重扫后发布
    W->>A: GET /machine/list，按版本更新目录
```

CLI 可能在网页发消息前就挂起了 `poll`，图中表示一次成功交付。订阅和领取可以先后到达，事件先持久到共享存储再返回确认。读者数不影响执行次数。

### 新建、改名与归档

```mermaid
sequenceDiagram
    participant W as Web
    participant A as API
    participant D as CLI
    participant H as 原生工具
    W->>A: POST /task，提交一个动作
    A-->>W: taskId，queued
    D->>A: POST /poll
    A-->>D: 当前动作、目标和租约
    alt create
        D->>H: 目标目录启动并发送首条消息
        H-->>D: 原生会话 ID 与生成结果
        D->>A: POST /event，user、bound 和增量
        A->>A: 绑定 sessionId、会话锁、latest
        A-->>D: ackSeq
    else rename
        D->>H: 写标题并回读
        H-->>D: 已确认的新标题
    else archive
        D->>H: 确认身份后归档
        H-->>D: 已移出活动清单
    end
    D->>A: POST /event，done 或 error
    A-->>D: ackSeq、state
    alt 当前会话
        W->>A: GET /task/stream，消费同一任务
        A-->>W: 绑定与增量或操作终态
    else 操作其他行
        W->>A: GET /task，按管理任务 ID 核实
        A-->>W: 终态，保持当前会话订阅
    end
    W->>A: GET /machine/list，变更时再 GET /catalog
```

- **新建**　收到 bound 前以 taskId 显示创建中。拿到 sessionId 后原位绑定。同一任务的 user 可在 bound 前后出现。首轮发出后仍需原生落盘及完成确认。
- **修改**　服务端收到原生确认后的 done 才更新标题。对其他行改名时 Web 通过操作摘要和更新后的清单取新标题，不把该行切为当前会话。
- **删除**　确认归档成功时，API 立即阻止该目标的旧正文读取、撤销 latest 并清理旧事件。Web 只在删除当前会话时清空当前视图。失败保留原记录。
- **清单并发**　写动作成功会改变对应工具的 revision。API 用已确认的变更更新可见清单，CLI 用新 revision 重扫。迟到的旧快照尾页不能覆盖新结果。

## 5 断网与重新进入

```mermaid
sequenceDiagram
    participant W as Web
    participant A as API 副本 A
    participant R as 共享 Redis
    participant B as API 副本 B
    participant D as CLI
    A-->>W: r01 的 1 至 3 已应用
    W->>W: 断网或关闭页面，旧读取结束
    D->>B: POST /event，继续上报 4 和 5
    B->>R: 原子追加，lastSeq=5
    B-->>D: ackSeq=5
    alt 同一页面且内存仍保留 1 至 3
        W->>B: GET /task?id=r01
        B-->>W: succeeded，lastSeq=5
        W->>B: GET /task/stream?id=r01&after=3
        B-->>W: 4 和 5
    else 整页重开，内存已丢失
        W->>B: GET /machine/list，核对活动任务
        B-->>W: 无活动生成
        W->>B: GET /task/latest，按会话查最新一轮
        B-->>W: r01，lastSeq=5
        W->>B: GET /task/stream?id=r01&after=0
        B-->>W: 重建 1 至 5
    end
```

同一任务在关页期间仍运行时，优先从 `activeTasks` 找回并追到流尾继续等待。尚未绑定的 create 使用已保存的 taskId 查 `GET /task`。另一浏览器已完成 r02 时，以 latest 指向的 r02 为准。latest 为空时禁止回退到记忆中的 r01。

| 顺序 | CLI 产生的事件 | API 的 lastSeq | 同一页面保留前三条 | 重新打开，内存为空 |
| --- | --- | --- | --- | --- |
| 1 | history，提问前历史 | 1 | 已有 | 恢复历史 |
| 2 | user，重连为什么会丢消息？ | 2 | 已有 | 恢复本轮问题 |
| 3 | delta，重连时 | 3 | 已有 | 开始回复 |
| 4 | delta，跳过了离线期间的消息。 | 4 | 只补后半句 | 拼接后半句 |
| 5 | done | 5 | 结束 | 结束 |

`ackSeq` 是 API 对 CLI 的连续写入确认，`lastSeq` 是服务端保存的最大连续序号，`lastAppliedSeq` 是浏览器已呈现的连续位置。请求中的 `after` 只取当前视图可用的 `lastAppliedSeq`。服务端已经完成也可能还有未读片段。完整请求与 NDJSON 示例见 [API 设计第 4.1 节](2026-12-23-agent-connections-api-design.md#41-上行确认和下行回放)。

## 6 状态机

以下状态分属不同对象。仅任务使用 `TaskSummary.state` 的五个协议值。机器的 `online`、工具的 `status` 另外返回。图中的中文进程、上传、订阅等状态用于说明内部行为。

### 6.1 CLI 守护进程与设备在线状态

```mermaid
stateDiagram-v2
    [*] --> Stopped
    state "已停止" as Stopped
    state "持锁并注册" as Registering
    state "已连接" as Online
    state "重连退避" as Backoff
    state "停止领取并收尾" as Draining
    Stopped --> Registering: aris agent start
    Registering --> Stopped: 注册失败或启动超时 10 秒
    Registering --> Online: register 成功
    Online --> Online: poll 心跳与独立上报
    Online --> Backoff: 临时网络故障
    Backoff --> Online: 原批次恢复且租约有效
    Backoff --> Draining: 身份失效或批次被替换
    Online --> Draining: stop、信号、配置变化或认证失败
    Backoff --> Draining: 本机停止或配置变化
    Draining --> Stopped: 中断自有任务、尽力 offline、释放锁
```

机器在线由 API 单独判断。注册成功即在线，轮询续心跳。当前批次 offline 或 60 秒无心跳即离线。断网时进程仍可能存活，`aris agent status` 需分别展示本机进程和最近成功上报。在线不能证明某个任务仍有租约。

### 6.2 单个工具的清单发布

```mermaid
stateDiagram-v2
    state "待同步" as Pending
    state "逐页暂存" as Staging
    state "可用" as Ready
    state "保留旧清单且禁止操作" as Disabled
    [*] --> Pending
    Pending --> Staging: 当前批次开始扫描
    Staging --> Staging: 还有下一页或同页同内容重试
    Staging --> Ready: ready 完整发布
    Staging --> Disabled: missing 或 degraded
    Staging --> Pending: 版本冲突，重新 poll 再扫
    Ready --> Staging: 定期扫描或写任务完成
    Disabled --> Staging: 重新探测
    Ready --> Pending: 守护进程更换批次
```

暂存不覆盖对外可见版本。`generation` 在一次启动内按工具递增，`baseRevision` 防止旧扫描覆盖已完成写入，`catalogId` 让 Web 确认全部页面来自同一可见版本。只有当前批次可用清单才能授权新任务。

### 6.3 API 任务生命周期

```mermaid
stateDiagram-v2
    [*] --> queued: POST /task 已受理
    queued --> running: poll 原子领取
    queued --> failed: 排队满 60 秒或目标失效
    running --> running: 有效续租或非终态事件
    running --> succeeded: done
    running --> failed: error 或 output_limit
    running --> interrupted: 主动下线、任务租约失效或中断
    succeeded --> [*]
    failed --> [*]
    interrupted --> [*]
```

入队前拒绝的请求没有任务。重复提交同 ID 同内容返回原摘要。同会话的 history、生成、改名与归档串行。running 不会回到 queued。中断与迟到的 done 竞争只保留先提交的终态。Web 关页不在任务状态迁移中。

### 6.4 CLI 单项执行与事件确认

```mermaid
stateDiagram-v2
    state "等待领取" as Idle
    state "校验租约与原生绑定" as Check
    state "本机执行" as Running
    state "停止自有进程" as Abort
    state "等待终态确认" as Finishing
    state "移除本机活动项" as Released
    [*] --> Idle
    Idle --> Check: poll 返回未执行的 taskId
    Check --> Running: 截止时间有效且目标吻合
    Check --> Finishing: 目标不匹配，报告失败
    Check --> Released: 租约缺失或已过期，禁止启动
    Running --> Running: 产生事件或 poll 有效续租
    Running --> Abort: 停止或本地租约失效
    Abort --> Finishing: 尝试报告 interrupted
    Running --> Finishing: 原生成功或失败
    Finishing --> Finishing: 有效期内重传未确认事件
    Finishing --> Released: 已确认终态或失去批次与租约
    Released --> [*]
```

- 相同 pollId 重试的领取结果保留 120 秒，交付前重算剩余租约。运行中不重复启动 taskId，完成后本机仍保留去重记录至少 120 秒。
- 只用 poll 的租约延长本机执行期限。截止时间为本次发出 poll 的单调时刻加 remainingMs 再减 5 秒。满载仍心跳，租约缺失立即停止对应任务。上报成功不替代本机续租确认。
- 每项任务只允许一个事件批次在途。产生 → 等待确认 → 仅移除 ackSeq 及之前的记录。网络错误用原序号和原内容重传。持续冲突停止该任务，禁止再调用模型。

### 6.5 Web 提交与回执核实

```mermaid
stateDiagram-v2
    state "可编辑" as Draft
    state "提交中" as Posting
    state "待核实" as Uncertain
    state "跟随原任务" as Tracking
    state "核对本机结果" as Inspect
    [*] --> Draft
    Draft --> Posting: 先保存 taskId，再提交一次
    Posting --> Tracking: API 已受理
    Posting --> Draft: 明确拒绝，保留输入
    Posting --> Uncertain: 连接中断或丢失回执
    Uncertain --> Uncertain: 仍不可达，保留标识
    Uncertain --> Tracking: GET /task 查到原任务
    Uncertain --> Posting: 确认未受理且用户以原 ID 和原文重试
    Uncertain --> Inspect: 原文丢失或已过幂等窗口
    Tracking --> Draft: 确认终态并刷新
    Inspect --> Draft: 人工核对后开始新操作
```

单次 10003 也可能来自过期或资源不可见，不能据此自动重发。未决写操作按原 ID 单独核实，不能用最新生成任务代替 rename 或 archive 的回执。

### 6.6 Web 读取与断点恢复

```mermaid
stateDiagram-v2
    state "定位目标与任务" as Locate
    state "接收和回放" as Follow
    state "核对摘要" as Verify
    state "等待手动重连" as Paused
    state "本轮已读完" as Finished
    state "只读或无可用记录" as ReadOnly
    state "读者已离开" as Detached
    [*] --> Locate
    Locate --> Follow: 已有可读任务，选择 after
    Locate --> ReadOnly: 离线或缺少读取能力且无可用任务
    Follow --> Follow: 应用连续事件后更新游标
    Follow --> Verify: 缺号、异常 EOF、轮转或 JWT 刷新
    Verify --> Follow: 尚在运行或仍有未读事件
    Verify --> Paused: 持续非法或反复无进展
    Paused --> Verify: 手动重新连接，仅 GET
    Verify --> Finished: 终态且已读至 lastSeq
    Follow --> Finished: 收到 done 或 error
    Verify --> Locate: 已过期，重新核对清单
    Follow --> Detached: 关页或切换目标
    Verify --> Detached: 关页或退出账号
    Detached --> Locate: 再次进入
    ReadOnly --> Locate: 设备恢复或改选目标
    Finished --> Locate: 下一轮或重新打开
```

读者只接受当前用户、当前视图版本和目标任务的事件。重复序号忽略，跳号时停在最后连续位置。空行每 10 秒保活，单次订阅最长 60 秒。切换会话或账号时取消旧读取，旧回调不能更新新页面。

## 7 失败与重试

| 发生位置 | 下一次调用 | 不可发生的副作用 |
| --- | --- | --- |
| Web 的 POST 丢失响应 | `GET /task?id=r01`，先核实原动作 | 仅凭超时创建另一个 taskId |
| CLI 领取响应丢失 | 同 `pollId` 重发 `POST /poll`，复核租约 | 执行两次同一任务 |
| CLI 上报确认丢失 | 用同一 seq 和内容重发 `POST /event` | 重复追加文本或再次运行 prompt |
| 浏览器只读到序号 3 | `GET /task` 后 `GET /task/stream?…&after=3` | 将 EOF 当成功或越过未应用片段 |
| 浏览器整页重开 | 重新定位任务，`after=0` | 只保存序号却跳过已丢失的屏幕内容 |
| 旧目录尾页迟到 | CLI 先 poll 再重扫，Web 重读 machine/list 后取第 0 页 | 混合两个版本或复活已归档会话 |
| 任务运行中收到 stop | CLI 停止领取，中止自己启动的进程，尽力 event 与 offline | 根据旧 PID 终止外部工具、重新派发旧任务 |
| 活动任务租约失效 | API 结算 interrupted，Web 读取终态并提示核对本机 | 守护进程重启后自动重跑 |
| 回放失效或已归档 | 刷新清单。仅对仍存在、在线且允许读取的会话请求 history | 通过旧 ID 绕过归档或恢复归档正文 |

接口业务错按顶层 `error.code` 判断。10001 / 10002 处理身份，10003 对不存在、越权、过期使用相同响应，10004 表示幂等冲突，10005 限流，10006 参数非法，10009 表示状态冲突。操作失败原因与 HTTP 错误分别处理，详见 [错误和观测](2026-12-23-agent-connections-api-design.md#7-失败处理和观测)。

**联调标准**　让副本 A 受理、副本 B 交付，在第 3 条之后关闭网页，丢弃第 4 条的上行确认。重连和刷新后均只出现一条原生提问、一条完整回复和一个终态。另测关页后继续运行、原生进程退出、旧启动批次、旧清单和其他账号无权读取。见 [J1 与 J2](../plans/2026-12-24-agent-connections.md)。
