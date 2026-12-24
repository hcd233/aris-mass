# API 设计 · 机器登记、任务调度与断点回放

[三端总览](2026-12-23-agent-connections-design.md) · [CLI](2026-12-23-agent-connections-cli-design.md) · [Web](2026-12-23-agent-connections-web-design.md)　｜　[实施计划](../plans/2026-12-24-agent-connections-api.md)

**跨端索引**　[11 个新增接口](2026-12-24-agent-connections-flows.md#1-接口总表) · [5 条调用链路](2026-12-24-agent-connections-flows.md#2-机器接入) · [6 张状态图](2026-12-24-agent-connections-flows.md#6-状态机) · [异常与重试](2026-12-24-agent-connections-flows.md#7-失败与重试)

本版在 [Agent 路由](../../../internal/router/agent.go) 中增加 11 个端点，CLI 侧 5 个 POST，Web 侧 5 个 GET 和 1 个 POST。详见下文 [CLI 端](#2-cli-接口)、[Web 端](#3-web-接口) 的请求与响应。

**职责**　API 验证请求者、保存已上报的清单、将操作交给指定机器、按顺序接收并转发结果。执行进程归本机守护进程所有，网页断开只结束这次读取。本文是三端字段、时序和错误处理的共同约定。

## 1. 身份与访问控制

| 标识 | 谁产生 | 用途与约束 |
| --- | --- | --- |
| `userId`、`apiKeyId` | 现有鉴权中间件 | 只从 context 取。Web 不提交 owner，CLI 不指定要替谁上报 |
| `deviceToken` | CLI 首次启用时随机生成 32 字节 | 每次 CLI 请求在 `X-Aris-Device` 传 base64url 无填充值。只保存在本机私有文件，Web 和日志均不可见 |
| `machineId` | 服务端按设备令牌原始字节的 SHA-256 摘要编码为小写十六进制 | 用户范围内的稳定公开 ID。CLI 每次由服务端重新推导，知道 ID 不能接任务。主机名只用于显示 |
| `bootId` | 守护进程每次启动生成 UUID | 区分同机启动批次。只有当前批次能领取与写回，旧进程的迟到响应不得覆盖新进程 |
| `harness`、`workspaceId`、`sessionId` | CLI 维护本地映射 | `codex` 或 `pi`，以及两个不透明 ID。它们与 `userId + machineId` 共同定位目标 |
| `taskId` | Web 对一次用户动作生成 UUID v4 | 同时用作提交幂等键。服务器按用户隔离。用于查状态和续传，不能代替鉴权 |
| `seq` | CLI 在每个任务内分配 | 从 1 连续递增。API 只有在超时等必须终止时才代写最后一条 |

CLI 沿用 `Authorization: Bearer <API Key>` 和 `APIKeyMiddleware`。[apikey.go](../../../internal/middleware/apikey.go) 向 Huma 上下文写入用户 ID、密钥 ID 与 `CtxKeyPermission`。仅 Agent 组增加 `LimitUserPermissionMiddleware(..., PermissionUser)`，模型导出和探活沿用原权限。拒绝缺失用户 ID、密钥 ID 或设备令牌。注册时绑定当前 `apiKeyId`，换 Key 需显式重启注册。

Web 路由挂在 [webapi.go](../../../internal/router/webapi.go) 的 JWT 组下，沿用限流，至少普通用户权限。管理员没有跨用户分支，demo、pending、匿名均不放行。所有查询先定用户再查资源。其他用户资源与不存在的资源统一返回 10003。CLI 无 Web 查询能力，Web 无上报、领取、代写事件能力。只接受可信 HTTPS 服务地址，本地回环联调例外。凭据不入查询串、日志或事件。

## 2. CLI 接口

统一前缀 `/api/cli/v1/agent`。全部为 POST，JSON 请求只含业务字段。成功响应为直接对象，失败走第 7 节。示例里的 `mac01`、`b01`、`w01`、`s01`、`r01` 等是缩写。时间为 UTC RFC 3339，在线状态由服务端接收时间计算。

| 路径 | 请求字段 | 成功响应 | 语义 |
| --- | --- | --- | --- |
| `/register` | `bootId, name, os, arch, version, protocolVersion` | `machineId, serverTime, heartbeatSeconds, offlineSeconds, catalogRevisions` | 注册或重试同次启动，协议首版为 1 |
| `/report` | `bootId, harness, status, version, capabilities, baseRevision, generation, part, parts, workspaces, sessions` | `generation, nextPart, committed` | 分页上传某工具的完整快照，见下文 |
| `/poll` | `bootId, pollId, capacity, activeTaskIds` | `task, serverTime, leases, catalogRevisions` | 兼作心跳，有空位时最多取一项。无任务时 `task: null` |
| `/event` | `bootId, taskId, events` | `ackSeq, state` | 校验任务归属及领取批次。成功意味着连续事件已写入共享存储 |
| `/offline` | `bootId` | `offline: true` | 主动下线，重复调用安全。迟到的旧批次不能踢掉新进程 |

同批次注册重试只更新在线时间。新批次接替前检查设备令牌，拒绝覆盖仍在线的另一批次。正常停止先下线，异常退出最多等待 60 秒租约过期。第一个新批次注册时结束上一批次遗留任务，不把旧操作交给新进程。守护进程因批次失效收到拒绝后退出，禁止循环抢占。

### 2.1 清单上报

```json
{
  "bootId": "b01", "harness": "codex", "version": "0.180.0",
  "status": "ready", "capabilities": ["history","create","send","rename","archive"],
  "baseRevision": 12, "generation": 7, "part": 0, "parts": 1,
  "workspaces": [
    {"workspaceId":"w01","path":"/Users/demo/code/aris-proxy-api","available":true}
  ],
  "sessions": [
    {"workspaceId":"w01","sessionId":"s01","title":"修复流式重连","updatedAt":"2026-12-23T14:00:00Z","busy":false,"capabilities":["history","send","rename","archive"]}
  ]
}
```

- `part`、`baseRevision` 与轮询的 `capacity` 为必填，合法的 0 必须显式传递。省略或传 null 返回 10006。
- `generation` 在同一启动批次、同一工具内递增。以 `(bootId, harness, generation)` 标识一次快照。按 `part=0..parts-1` 顺序上传，每页建议不超过 256 KiB。工作目录和会话可以跨页，合并后每个目录仅一条，每条会话必须指向存在的目录。拒绝重复 ID、无效时间、越界页、乱序页和未知能力。
- `catalogRevisions` 是服务器按工具维护的变更计数，例如 `{"codex":12,"pi":4}`。守护进程在扫描开始前记下该工具的计数，整轮各页都带同一个 `baseRevision`。成功的 create、send、rename、archive 在提交终态时原子递增计数。最后一页发布必须同时匹配当前 bootId、baseRevision 和递增的 generation。旧扫描的尾页即便跨 Pod 迟到也返回 10009，CLI 重新 poll 后从头扫描，不能给旧数据换版本号重发。
- 暂存页重试须内容一致。收全后一次性替换当前版本指针，返回 `committed=true`。中途失败保留上次完整快照。页数、总字节上限建议为每工具 128 页、16 MiB，超过时标记异常，不能静默截断后覆盖旧目录。
- `ready` 可以携带空列表。`missing` 表示确定没有安装，`degraded` 表示扫描或协议失败。后两者用单页空数组更新状态，保留最后成功的清单供查看，禁用该工具的任务。某一工具出错不影响另一工具。守护进程重启后，旧批次的清单只能查看，直到本批次完整上报。
- `path` 是本机显示路径，永远不作为 Web 指令参数。清单不得包含历史正文、工具参数、原始原生文件路径或配置内容。工具未提供标题时使用无敏感内容的占位名。

### 2.2 领取、并发与租约

```json
{"bootId":"b01","pollId":"p01","capacity":1,"activeTaskIds":[]}
```

```json
{
  "task":{
    "taskId":"r01","action":"send","machineId":"mac01","harness":"codex",
    "workspaceId":"w01","sessionId":"s01","text":"重连为什么会丢消息？"
  },
  "serverTime":"2026-12-23T15:00:00Z",
  "leases":[{"taskId":"r01","remainingMs":60000}],
  "catalogRevisions":{"codex":12,"pi":4}
}
```

一个守护进程同一时刻只挂一个轮询。有空位时最多等待 15 秒，机器满载时 `capacity=0` 只续心跳，每 15 秒一次。可用 Redis 通知唤醒轮询，队列始终是事实来源。等待前后均检查队列。API 只在实际交付时原子标记 running，记录 `bootId + pollId`。重试同一 `pollId` 返回同一领取结果，不能多取一项。CLI 在收到响应前不更换 `pollId`，本机对 `taskId` 去重。

当本轮 `activeTaskIds` 中有任务已结束或租约失效，API 提前结束等待。守护进程成功上报新建、发送、改名或归档的终态后，下一轮先用 `capacity=0` 取回新清单版本，再恢复正常领取。多个写入同时完成时可共用这次心跳。写入前发出的迟到响应不能更新写后的清单。

`activeTaskIds` 只续期已归该设备和批次的运行任务。成功写入事件也续期。若心跳成功但某任务不再被报告，最多 60 秒后将其标为中断，避免一直显示运行。任务租约与机器心跳独立。声明自己持有其他机器的任务无效，客户端不能借此获得任务数据。

每次 poll 返回 `leases`，只列本次领取及本次报告中仍然有效的任务。服务端以统一时钟检查过期，再续期，返回最新剩余毫秒数。相同 pollId 重试可复用交付结果，但必须重算租约，已终止或到期的任务不得重新下发。CLI 以本次请求发出时的单调时间为起点，减去 5 秒安全余量。保守截止时间已过的领取结果不得执行。已报告任务缺少有效租约时立即停止该任务。临时断网无法续约时到本地截止时间主动中止，不等 API 再次上线。只有 poll 响应可以延长本地执行期限。

## 3. Web 接口

统一前缀 `/api/web/v1/agent`。含目录、消息、状态的响应设置 `Cache-Control: no-store`。不会额外包一层 `data`。

| 方法和路径 | 返回内容 |
| --- | --- |
| `GET /machine/list` | `machines[]`，含每台机器当前工具、清单版本和 `activeTasks`。只列当事用户 |
| `GET /catalog?machineId=mac01&harness=codex&catalogId=c07&part=0` | `catalogId, part, parts, workspaces[], sessions[]`。字段沿用上报样例，去掉 CLI 身份信息 |
| `POST /task` | 验证并提交一次操作，返回 `{task: TaskSummary}`。只表示已受理 |
| `GET /task?id=r01` | `{task: TaskSummary}`，用于刷新和提交回执不确定时查询 |
| `GET /task/latest?machineId=mac01&harness=codex&workspaceId=w01&sessionId=s01` | `{task: TaskSummary 或 null}`。按当前用户和原生会话定位最近的 create / send，即使另一浏览器发起或机器已经离线也可查。无可用回放时返回 null |
| `GET /task/stream?id=r01&after=3` | `application/x-ndjson`，只发 `seq > 3` 的已存在与新增记录。默认 `after=0` |

```json
{
  "machines":[{
    "machineId":"mac01","name":"MacBook Pro","os":"darwin","arch":"arm64","version":"1.0.0",
    "online":true,"lastSeenAt":"2026-12-23T15:00:01Z",
    "harnesses":[{
      "harness":"codex","version":"0.180.0","status":"ready",
      "capabilities":["history","create","send","rename","archive"],
      "catalogId":"c07","parts":1,"workspaceCount":1,"sessionCount":1
    }],
    "activeTasks":[{
      "taskId":"r01","action":"send","machineId":"mac01","harness":"codex",
      "workspaceId":"w01","sessionId":"s01","state":"running","lastSeq":3,
      "createdAt":"2026-12-23T15:00:00Z","updatedAt":"2026-12-23T15:00:01Z"
    }]
  }]
}
```

`catalogId` 由 API 在可见清单改变时分配，不向 Web 暴露 `bootId`。列表分页过程中版本失效返回 10009，Web 重读机器列表后从新版本第 0 页获取，不拼接两版。清单缺失时 `catalogId` 为空，`parts=0`。`TaskSummary` 见 `activeTasks` 中的样例，终态可另含 `reason`。新建尚未绑定原会话时省略 `sessionId`。目录、任务摘要均不含用户提问。

### 3.1 提交动作

```json
{
  "taskId":"r01","action":"send","machineId":"mac01","harness":"codex",
  "workspaceId":"w01","sessionId":"s01","text":"重连为什么会丢消息？"
}
```

公共必填 `taskId, action, machineId, harness, workspaceId`。其余只允许下表字段。服务端在当前用户可见的清单中验证完整目标组合、能力及忙碌状态。CLI 在执行前再校验一次。以下规则同时用于 API 校验与 Web 按钮状态。

- 工具 `capabilities` 是上限。会话项必须带 `capabilities`，取两者交集，缺失按空集合处理。目录 `available=false`、原生提供方不匹配或能识别的外部占用只允许 history，且要求适配器能安全读取。create 需要工具允许、目录可用。其余写操作还要求会话支持且空闲。
- 离线、工具状态异常或无本机读取能力时，不能提交 history。已授权的摘要与回放仍可查询。history 只读不需要可执行 cwd。

| action | 其他字段 | 预期结果 |
| --- | --- | --- |
| `history` | `sessionId` 必填，`before` 可选 | 当前分支最近一页或指定锚点之前的历史。不会向模型发消息 |
| `create` | `text` 必填，可选 `title` | 在该目录用首条消息创建原生会话。通过 bound 事件告知 `sessionId` |
| `send` | `sessionId, text` | 向原会话发送一轮，历史快照取在本次输入之前 |
| `rename` | `sessionId, title` | 原生改名成功后返回新标题 |
| `archive` | `sessionId` | 原生归档成功后从活动清单移除 |

正文去空白后不可为空，保留原文换行和缩进，建议限制 64 KiB。标题修剪空白，1–120 字符，拒绝控制字符。`before` 为 CLI 生成的游标，绑定具体会话和分支，禁止携带文件路径。请求中的 shell、路径、环境覆盖、密钥、用户 ID 和管理标志一律拒绝。

## 4. 任务与事件协议

```mermaid
stateDiagram-v2
    [*] --> queued: 校验通过并占用目标
    queued --> running: 指定机器原子领取
    queued --> failed: 超时或目标失效
    running --> succeeded: done
    running --> failed: error
    running --> interrupted: 守护进程停止或任务租约失效
    succeeded --> [*]
    failed --> [*]
    interrupted --> [*]
```

- 同一用户和 `taskId` 先校验请求内容摘要。相同内容返回原摘要，不重复入队，即便机器现在离线。相同 ID 不同内容返回 10004。幂等有效期与任务记录一致，过期操作禁止自动重提。
- 检查、入队、创建记录、占用目标是一次原子操作。相同会话串行，包括读取历史。已有任务时返回 10009，Web 从 `activeTasks` 确认是跟随生成还是等待短操作结束。新建按 `taskId` 互斥，bound 时原子绑定原生会话锁。不同会话可并行。
- 排队超过 60 秒未领取时写 `error / queue_timeout`。运行任务失去租约或主动下线后写 `error / interrupted`，状态为 `interrupted`。终态不可逆，释放锁必须校验持有者。停止、过期与迟到的 done 竞态只允许一个终态。没有从 running 返回 queued 的路径。
- 执行中断不代表本地操作一定没有生效。对已领取任务禁止服务端自动重派。用户先查看本机同步结果再决定下一步。

### 4.1 上行确认和下行回放

```json
{
  "bootId":"b01","taskId":"r01",
  "events":[
    {"seq":3,"type":"delta","messageId":"a1","text":"重连时"},
    {"seq":4,"type":"delta","messageId":"a1","text":"跳过了离线期间的消息。"}
  ]
}
```

假设之前已收到 1、2，成功响应为 `{"ackSeq":4,"state":"running"}`。CLI 仅移除已确认的前缀。重复的同一序号、相同内容返回现有确认值。相同序号不同内容、序号跳跃或终态后新增内容均拒绝，返回 10009。批次校验全部通过才追加，冲突后 CLI 退回本地最后确认点，逐条重试原记录。持续冲突停止上报该任务并报告异常，绝不能重新调用模型。

浏览器从 `after=0` 读取 r01 的完整示例。每行是独立 JSON，换行符为 LF。服务端补入 `taskId`。真实时间在消息或任务摘要中提供。

```ndjson
{"taskId":"r01","seq":1,"type":"history","messages":[{"messageId":"h1","role":"user","text":"查一下流式接口。","createdAt":"2026-12-23T14:00:00Z"}],"before":null}
{"taskId":"r01","seq":2,"type":"user","messageId":"u1","text":"重连为什么会丢消息？","createdAt":"2026-12-23T15:00:00Z"}
{"taskId":"r01","seq":3,"type":"delta","messageId":"a1","text":"重连时"}
{"taskId":"r01","seq":4,"type":"delta","messageId":"a1","text":"跳过了离线期间的消息。"}
{"taskId":"r01","seq":5,"type":"done","sessionId":"s01","title":"修复流式重连"}
```

| type | 附加字段与约束 |
| --- | --- |
| `bound` | create 专用，`sessionId` 必填，`title` 可选。将临时目标映射到本机 ID。绑定成功后才能把它作为独立会话展示 |
| `history` | `messages[]` 按时间正序，每条含 `messageId, role, text, createdAt`。角色仅 user / assistant。非空 `before` 表示还有更早内容。单轮 send 在输入前固定一页作为恢复基线 |
| `user` | `messageId, text, createdAt`。表示本轮输入，不能推断模型已经执行成功 |
| `delta` | `messageId, text`。同一消息依序追加。完整结果兜底只补未发送部分，不重复追加 |
| `tool` | 可选，`toolId, name, phase`。阶段为 started、finished、failed。只允许安全的工具名和状态，不带参数及输出 |
| `done` | 成功终态，`sessionId` 必填，`title` 可选。原生操作确认完成后发出 |
| `error` | 失败或中断终态，`reason` 为稳定枚举，保留已确认的部分回复。无原始 stderr |

历史项 `messageId` 在同一原生会话的不同任务和不同页中必须稳定唯一。实时 user、delta、tool 的局部 ID 只在 taskId 内唯一。Web 以 history 原生窗口整体替换已结束的实时轮次，不能拿局部 ID 跨任务合并。

history 操作产生一页 history 后 done。create 允许在 user 之后才拿到 bound，但成功前必须绑定。send 先发 history、user，再发增量。rename 和 archive 只返回终态。任何动作都可能提前 error。若本机操作已成功但重扫失败，仍如实返回 done，同时标记清单待更新。API 将新建、改名和归档结果叠加到当前视图并改变 `catalogId`，直到后续完整重扫确认。守护进程丢弃操作前已开始但尚未发布的过时扫描，防止归档项短暂复现。

### 4.2 订阅读取

1. 握手前完成鉴权、所有者、过期和游标校验。负数或大于当前 `lastSeq` 的游标返回 10006。握手成功使用 `application/x-ndjson`、`X-Accel-Buffering: no`，禁用代理缓冲和影响实时性的压缩。
2. 从同一 Redis 事件流读取严格大于 `after` 的记录。追上尾部后继续以最后一条的序号等待，实时和回放共用同一来源，不在两套队列之间切换。每批立即 flush。空闲 10 秒写空行保活，空行不推进游标。
3. 读到终态立即结束。若 `after` 已等于终态序号则返回空流。单次订阅最长建议 60 秒，客户端通过摘要区分正常结束与轮转。写失败、页面离开、JWT 需要续期、Pod 排空仅结束当前读者。**连接 EOF 不能当作任务成功。**
4. 断点示例中 `after=3` 只得到 4、5。内存已丢失时从 0 重建。CLI 重试第 4 条、API 扩容、另一个标签页同时读取都不会重复触发 send。

## 5. 共享状态与清理

建议首期复用 Redis，避免要求浏览器和 CLI 连接同一 Pod。所有键以 `aris:agent:{u:<userId>}:` 开头，花括号中的用户范围使需要原子更新的数据可放在同一槽。下面列出逻辑后缀和建议保留期，具体容量由压测校准。

| 键后缀 | 结构与用途 | 到期和边界 |
| --- | --- | --- |
| `machines`、`machine:<m>` | ZSET 按最后心跳排序，HASH 保存登记信息、当前批次、密钥 ID 和各工具清单指针 | 60 秒无心跳离线。清单与机器离线 7 天后清理，读列表时剪除失效成员 |
| `catalog:<m>:<h>:<version>` | 分页快照、按目标 ID 的成员索引与计数，旧版本延迟回收 | 暂存和被替换版本 5 分钟，当前版本随机器续期。读取必须验证当前指针 |
| `queue:<m>`、`active:<m>` | 排队与活动任务 ZSET，分数为领取或运行截止时间 | 排队与运行中合计建议每台机器最多 16 项。本机默认并行 2 项 |
| `poll:<m>:<boot>:<pollId>` | 领取结果映射，只记任务 ID 或空结果 | 120 秒，复用前复核状态和批次 |
| `lock:<m>:<h>:<w>:<s>` | 会话占用者 taskId | 覆盖任务租约并同步续期，过期先结算旧任务再发起新动作 |
| `task:<r>`、`events:<r>` | HASH 保存任务摘要、输入摘要和待投递内容，Stream 用 `<seq>-0` 作为记录 ID | 活动续期。终态删除待投递内容，create / send 最后一次写入后 24 小时，history 10 分钟，改名和归档结果 24 小时 |
| `latest:<m>:<h>:<w>:<s>` | 最近一次生成任务 ID。send 受理或 create 绑定时更新，只认当前用户和完整目标组合。历史、改名不会覆盖 | 活动续期，终态 24 小时，归档立即失效。最新任务失效时不倒退显示更旧的任务 |
| `sessionTasks:<m>:<h>:<w>:<s>` | ZSET 索引该会话仍可回放的任务，分数为过期时间 | 剪除过期成员。归档后禁止读取该会话旧正文并异步清理，保留无正文的归档回执 |

- 最近任务只在它确实有可显示的回放时作为正文来源。若最新任务只有错误，返回它的状态并引导用户查看本机历史。归档后封锁该目标下包括 latest、历史及生成事件的所有旧正文读取。已归档任务中的幂等回执不保留正文。
- 用原子事务或短 Lua 脚本处理提交、领取、事件追加和终态释放。脚本只检查小字段、索引与状态，快照解析在应用层完成。追加前检查连续性、去重摘要、终态与字节预算。Redis 事务中途不提供回滚，先完成所有会失败的校验。
- 读取使用按序号的 `XREAD`，阻塞有界且支持取消。同一用户跨实例最多 4 个并发订阅。单实例读者最多使用 Redis 连接池的一半，连接池上限为 1 时不接收订阅。每次等待返回后复核访问标记，归档后拒绝新订阅并终止既有旧任务订阅。
- 在 poll、提交、查询、订阅读取时按机器结算已超时任务，单次工作受队列上限约束。无流量时由键的 TTL 兜底。存储不可用时拒绝新任务，CLI 重试原序号，Web 重连原任务。禁止改投本地内存队列。
- 建议每个事件批次最多 64 条、256 KiB，单次历史页最多 50 条、128 KiB，按编码后的长度校验。超长消息用显式截断提示和本机查看指引。每个任务回放上限 8 MiB 或 16,384 条，另留终态空间，不静默裁掉开头。达到上限终止本轮传输，标注 `output_limit`，告知用户核对原生会话执行情况。每个用户的保留事件按 JSON 编码字节数合计，达到 64 MiB 后拒绝新操作（10005）。已接收的任务可以完成，因此这个阈值并非内存硬上限。

## 6. 项目落点

| 位置 | 职责 |
| --- | --- |
| `internal/common/constant/`、`internal/common/agentwire/`、`internal/dto/agent.go` | 统一两端 CLI 路径、Redis 键、Huma Body、query、响应与事件字段。DTO 时间用 time.Time，使用具体结构 |
| `internal/router/{cli,webapi,agent}.go`、`internal/middleware/{apikey,jwt,log}.go` | 注册分区、注入权限、鉴权、限流与敏感请求日志过滤 |
| `internal/handler/agent.go` | 提取上下文，映射响应。流式沿用 [dataset.go](../../../internal/handler/dataset.go) 的 Huma、Fiber 与 `response.SendStreamWriter`，不在回调中持有可复用 Fiber 请求对象 |
| `internal/application/agentconnection/{port,command,query}/` | 目标校验、动作路由、状态转换与回放。存储通过端口注入 |
| `internal/infrastructure/cache/`、`internal/bootstrap/modules/` | Redis 实现、原子条件更新和 Fx 装配，依赖图由 bootstrap 测试守护 |

## 7. 失败处理和观测

沿用顶层 `{"error":{"code":10009,"message":"…"}}`。管理接口业务错误通常为 HTTP 200。CLI 同时处理 API Key 中间件的 401、服务不可用和网络失败，不能仅凭 2xx 判定成功。流已开始后的任务失败写入有序 error 事件，基础设施读失败只断开连接。

| 场景 | 结果与客户端动作 |
| --- | --- |
| 未登录、Key 无效 / 禁止访问 | 10001 / 10002。Web 按现有策略刷新一次。CLI 认证失效停止接单 |
| 资源不存在、越权、回放已过期 | 10003。刷新机器清单，目标仍存在时允许在线读取本机历史 |
| 同一 ID 不同输入、限流、参数非法 | 10004 / 10005 / 10006。分别停止重试、退避、修正输入 |
| 机器离线、会话忙、快照过期、批次或序号冲突 | 10009。按调用的接口重新读取状态，不能通过重试绕过互斥 |
| 入队后失败 | `queue_timeout, interrupted, target_changed, busy, unsupported, approval_required, native_error, output_limit, history_changed`。Web 对 reason 本地化，不能用错误文案分支 |

记录 traceID、动作、耗时、队列深度、领取延迟、回放条数、拒绝和超时原因。指标标签不使用机器、用户或会话 ID。请求体、完整路径、标题、对话、设备令牌、密钥、原始标准错误均不入日志。日志采集和错误兜底也要验证脱敏。

## 8. 可验证的后端契约

- `test/unit/agent_connection/` 验证协议、必填字段和合法零值。`test/e2e/agent_connection/` 在隔离的 Redis 中验证缺页不发布、旧批次拒绝、同一请求并发提交、同序号不同内容、队列与任务超时、终态竞态、归档后的读取拒绝、过期清理。专测续约响应迟到、上个快照尾页迟到、只读会话、第二浏览器查询 latest、跨页消息 ID 稳定性。
- `test/e2e/agent_connection/` 自装配两个 API 实例共享 Redis。A 接受 r01，B 下发，A 写 1–3，断开，B 写 4–5，向另一实例读 after=3 只返回 4、5。从 0 读完整结果并断言每个 seq 只出现一次。用实际 Redis 覆盖阻塞读和事务行为。
- 交叉测试相同主机名、同一用户的第二套设备令牌、不同用户相同 ID、另一账号的管理员、demo、pending、被吊销的 Key。禁止通过伪造机器 ID、任务 ID、工作目录或 sessionId 访问目标。
- 核对 Huma 实际响应无额外 Body 层，NDJSON 首字节在终态之前可读，JWT 过期可恢复，流关闭后不泄漏读取协程。运行依赖图、现有 CLI 探活、模型导出、统一错误契约和全仓 lint 回归。
