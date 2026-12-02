# 订阅账号调度二期设计：会话识别、缓存亲和、被动额度与按额度调度

> 日期：2026-12-01
> 状态：待批准（brainstorming 产出）
> 前置：[订阅账号 OAuth 池化设计](2026-10-18-oauth-subscription-pooling-design.md)。该文 §1.3 把「额度阈值调度联动」「响应头被动采集额度」列为二期，本文就是这个二期。
> 参考：yetone/magpie（MIT）的 `internal/gateway/affinity.go`、`internal/routes/strategies.go`、`internal/gateway/{burst,concurrency,sink}.go`、`claudetui/tap.go`、`gateway/codex_limits.go`。只借鉴机制与协议事实（响应头名、量纲），不复制代码。

## 1. 背景

aris 已经把 Claude / Codex 订阅账号接成 `oauth_anthropic` / `oauth_openai` 端点，并复用了 priority/weight 调度、5 分钟会话亲和、fallback 与熔断。实际使用中有四个缺口：

1. **会话识别太窄**：亲和键只认 `X-Opencode-Session` / `X-Session-Id`。Claude Code、Codex、Pi、WorkBuddy/CodeBuddy 自带的会话头都不认，只能回退到「别名 + 首条 user 文本」指纹，开场白相同的两个对话会被当成一个。
2. **亲和与缓存寿命脱节**：亲和固定 TTL 5 分钟，并且在流刚建立时就写入。Codex（ChatGPT 后端约 1h）和写了 1h 缓存的 Claude 对话，空闲 5 分钟后会被换到别的账号，已建好的 prompt cache 白白浪费。
3. **额度只展示，不参与调度**：额度快照只靠 cron 每 30 分钟探测一次。调度时完全不看额度，一个账号用到 99% 了还排在第一，只能等它 429 后再 fallback。
4. **订阅账号的并发与 429 处理不适配**：同一时刻规划的请求都会打到排在第一的账号；按 Key 的信号量（≤32，等 1 秒）对订阅账号太宽；429 还会先在同一个账号上指数退避重试，这正是厂商风控会注意的行为。

## 2. 范围

本项目对应调研清单里的 **P0 全部（1–3）+ P1 的调度部分（4–6）**，它们共享同一条请求路径和同一组数据（亲和、额度快照、候选顺序），所以合成一个项目交付。

| 编号 | 能力 | 本文章节 |
| --- | --- | --- |
| A1 | 原生会话头扩充 + Claude Code 子代理识别 | §4.1 |
| A2 | 缓存感知亲和 | §4.2 |
| A3 | 从响应头被动更新额度 | §4.3 |
| A4 | 按额度调度（Smart）+ 429 沉底（sink） | §4.4 |
| A5 | 同时到达的请求按在途数打散 | §4.4（Smart 的平局规则） |
| A6 | 订阅账号单账号并发上限 + 满载排队 + 429 不同号重试 | §4.5 |

调研清单 P1 的其余项（循环守卫、落库脱敏、熔断后后台探测、Trace 摄入）不在本文，处理意见见 §9。

### 2.1 目标

- 同一对话（含工具回合）稳定落在同一个订阅账号上，直到缓存失效、账号接近用尽或被限流。
- 每次订阅请求的响应头都会刷新该账号的额度快照，额度信息延迟从 ≤30 分钟降到 ≤30 秒级（单 Pod 节流）。
- 同一优先级档内，先用额度最快重置的订阅账号；接近用尽或刚被 429 的账号自动排到后面。
- 单个订阅账号同时在途的请求有上限；调度先把请求分给未满的账号，全部满了才排队。

### 2.2 非目标

- 不做 magpie 那套可按组选择的路由策略（pace / rotate / usage / weight / cheap 等）。订阅账号只用一种默认策略 Smart，api_key 端点仍是现有的加权洗牌。
- 不做用户为单个账号设置用量上限（magpie 的 usage cap / nearCap 串行）。aris 没有这个配置概念，没有上限，也就没有「接近上限」可串行。
- 不新增 DB 列，不改前端。全局配置走 viper（§6）。
- 不对存量 Session 回填子代理 metadata。

### 2.3 反目标（做出来即失败）

- api_key 端点的优先级分档与权重比例发生变化。额度调度（A4）、sink 和并发排队（A6）只作用于订阅端点。缓存感知亲和（A2）对所有端点统一生效，这是有意的改变：DeepSeek、Anthropic API Key 这类端点同样受益于按缓存寿命粘住。
- 订阅额度读写出错导致请求失败：额度相关读写一律 fail-open，最坏退化为现状。
- 为了调度在热路径上额外多出 ≥2 次 Redis 往返或任何同步 DB 写。

## 3. 关键决策

标「我定」的是实现者（阿诺）的判断，成栋可以推翻；其余是协议事实或已有约定。

| # | 决策 | 理由 |
| --- | --- | --- |
| D1 | 会话头按固定优先级读取（§4.1），全部取 sha256 摘要再进 Redis key | 沿用现有「客户端可控值不原样拼 key」的约束 |
| D2 | 子代理请求的亲和键 = 会话 + 子代理 ID（我定） | 子代理的 system/首条消息与主对话不同，缓存前缀本来就不共享；分开后子代理可以被调度到别的账号，摊薄主账号压力 |
| D3 | 子代理关系写进 Session metadata 的保留键 `aris_client_session_id` / `aris_agent_id` / `aris_parent_agent_id`（我定） | 不加列；数据集侧可据此把子代理会话挂回父对话 |
| D4 | 亲和改到**调用收尾**、拿到 usage 之后才写入，Redis key 换新前缀 `affinity:v2:` | 只有收尾才知道缓存读写量和是否写了 1h 缓存；换前缀避免新旧 Pod 滚动期间互相读到不兼容的值，代价是上线后约 5 分钟亲和命中率下降 |
| D5 | 被动额度只解析 5h/7d（Claude）和 primary/secondary（Codex），**合并**进现有快照，不整体覆盖（我定） | 响应头不含 `seven_day_sonnet` 等窗口，整体覆盖会把 cron 探测到的窗口抹掉 |
| D6 | 额度写库按「每账号、每窗口、每 Pod 30 秒一次」节流，同响应内合并获准窗口，异步写；账号的额度分级（健康 / 偏低 / 用尽，见 §4.4）发生变化时绕过节流立即写一次（我定） | 2 个 Pod 下每账号最多约 4 次/分钟写库；关键状态变化不等节流，到了用尽状态也不会每个请求都写 |
| D7 | Smart 只重排**同一优先级档内的订阅账号**，api_key 端点留在原来的加权位置（我定） | 成栋的既有用法是「订阅优先、API Key 兜底」靠 priority 分档实现；混在同一档时保留权重语义，只决定「先用哪个订阅账号」 |
| D8 | 已用尽（≥98%）和被 429 沉底的候选移到所在档尾部，亲和不再把它们置顶（我定） | 对应 magpie：亲和只在「上次回答它的账号仍可用」时生效 |
| D9 | sink 只作用于订阅端点，用 Redis 记录（跨 Pod），TTL 30 分钟；在途数只在 Pod 内统计（我定） | 守住 §2.3：api_key 的 429 行为不变；沉底需要跨 Pod 一致；在途数用于打散同一 Pod 内的突发，跨 Pod 再加一次 Redis 往返不值得 |
| D10 | 订阅账号上游返回 429 时**不在同一账号上重试**，直接 fallback 并 sink（我定） | 同账号退避重试既浪费时间，又是风控信号 |
| D11 | 订阅账号使用独立的并发信号量，按 Pod 计（默认 2，两 Pod 合计约 4）。**满了就排队**（默认最多 30 秒），不做「试一次就换号」；换号由调度提前完成：已满的账号排到未满账号后面（§4.4），所以只有所有可用订阅账号都满时才会真正排队（我定） | 「试一次就换号」在排序后会一路滑到已用尽或沉底的账号上去排队（builder check 发现）；亲和置顶的账号满了也应该等它，以保住缓存。magpie 的原则是「等待不算失败」。槽位会一直占到整条流读完（`BindLease`），而 `write.timeout` 默认 5 分钟，所以排队上限取 30 秒，不挤占流式响应的时长 |

## 4. 设计

### 4.1 A1 原生会话头

**读取顺序**（第一个非空值生效；名字大小写不敏感）：

1. `X-Opencode-Session`
2. `X-Session-Id`
3. `x-session-affinity`（Pi / omp）
4. `session_id`（Codex）
5. `session-id`
6. `x-claude-code-session-id`（Claude Code）
7. `x-conversation-id`（WorkBuddy / CodeBuddy）
8. `x-deepseek-harness-session-id`（DSH）
9. `x-grok-session-id`（Grok Build）。**例外**：同时带 `x-grok-conv-id` 且两者不同时，这是回合结束后的摘要请求，视为没有会话头

1、2 保持在最前，存量客户端的亲和键不变。值超过 128 字符时截断后再取摘要。

**子代理**：请求带 `x-claude-code-agent-id`（可选 `x-claude-code-parent-agent-id`）时：

- 亲和键 = digest(会话值 + NUL + agent-id)（D2）。没有会话头时，仍按现有指纹回退规则处理，不使用 agent-id。
- `MessageStoreTask.Metadata` 写入 `aris_client_session_id`、`aris_agent_id`、`aris_parent_agent_id`（有值才写）。Metadata 为 nil 时新建 map。快照合并时 metadata 以最新一次为准（现有行为），这三个值在对话内是稳定的，不受影响。
- 主对话请求只写 `aris_client_session_id`。

**常量**：头名列表放 `internal/common/constant/http.go`，元数据键名放 `constant`。读取逻辑仍在 `usecase/affinity.go` 的 `AffinityKey`，签名扩展为同时返回会话元数据，供 store 路径复用。

### 4.2 A2 缓存感知亲和

**Redis 值**：`affinity:v2:{userID}:{alias}:{key}` → `{endpointID}|{worth}`（worth = 上次调用的缓存价值，单位 token）。TTL 就是「缓存多久变冷」。

**写入时机**：每次调用收尾、上游成功（非流式 200 / 流式正常结束）时写入。实现方式（我定）：`runWithFallback` 的每次尝试前，在 ctx 里放一张「亲和票据」（userID、alias、key、endpointID、端点认证类型与 baseURL、提交函数）；`recordModelCall` 在成功分支里拿出票据，用 usage 计算 worth 和 TTL 后提交。这样 8 条转发路径共用一个收口，不用改 `recordModelCall` 的 20 多个调用点。原来在 dispatch 成功时调用的 `rememberAffinity` 删掉。

**worth 计算**（审计任务里的四维 token 已归一化为互斥口径）：

- worth = `CacheReadInputTokens + CacheCreationInputTokens`
- worth 为 0、上游协议是 OpenAI 系（Chat / Responses）且 `InputTokens ≥ 1024` 时，worth = `InputTokens`。OpenAI 系是自动前缀缓存，首轮读 0、也不报写入，但它确实缓存了这次 prompt（magpie：「写入也算读」）。

**TTL（变冷时间）**：

| 条件 | TTL |
| --- | --- |
| 本次 `CacheCreation1hInputTokens > 0` | 1h |
| 端点是 `oauth_openai`（ChatGPT 后端） | 1h |
| baseURL 主机是 `api.deepseek.com` | 1h |
| 其他 | 5 分钟（现值） |

`// ponytail:` 标注：只看本次调用是否写了 1h 缓存，不追踪更早写入的 1h 段（magpie 的 hourCache）。升级路径：值里多存一个 1h 写入时间戳。

**读取与粘住判定**（`ResolveCandidatesWithAffinity`）：

- 命中亲和值，并且满足以下任一条件时，把该端点置顶：
  - **轮内**：本次请求是 agent 回传工具结果。Chat 的最后一条消息 role=tool；Anthropic 的最后一条 user 消息里有 `tool_result` 块；Responses 的最后一个 input item 是 `function_call_output` / `custom_tool_call_output`。
  - **跨轮**：worth ≥ 1024。
- 例外：该端点在 §4.4 中被判为「已用尽」或「已沉底」时不置顶。轮内也不例外，账号都打不通了，粘住只会多一次失败。
- 读写失败 fail-open（现有约定）。
- fallback 换到别的端点并成功收尾后，亲和改写为新端点（现有语义不变）。
- 本节规则对 api_key 与订阅端点统一生效（见 §2.3）。
- `llm.route.attempt` 日志增加 `affinity` 字段：`stick` / `cold` / `yield_spent` / `yield_sunk` / `miss` / `none`。

### 4.3 A3 被动额度

**接入点**：`transport.sendUpstreamHTTP` 拿到响应头之后、判断状态码之前，状态码不限（200 和 429 都要读）。只对 OAuth 端点调用 `QuotaObserver.Observe(ctx, endpointID, authType, header)`。

- `vo.UpstreamEndpoint` 增加 `EndpointID uint`，两类端点都填。
- `QuotaObserver` 接口定义在 `usecase/port.go`（沿用「application 定义端口、transport 实现/调用」的方向），实现放 `application/llmproxy/oauthquota`，经 fx 注入两个 proxy。

**解析**（纯函数，放 `oauthquota`，用响应头 fixture 做单测）：

| 账号 | 头 | 量纲 | 映射到 `QuotaWindow` |
| --- | --- | --- | --- |
| Claude | `anthropic-ratelimit-unified-5h-utilization` / `-5h-reset` | 0–1 小数 / Unix 秒 | `five_hour`, ×100, 300 分钟 |
| Claude | `anthropic-ratelimit-unified-7d-utilization` / `-7d-reset` | 同上 | `seven_day`, ×100, 10080 分钟 |
| Claude | `anthropic-ratelimit-unified-status` / `-{5h,7d}-status` | `allowed` / `allowed_warning` / `rejected` | `rejected` 时该窗口按 100% 记 |
| Codex | `x-codex-primary-used-percent` / `-window-minutes` / `-reset-at`（缺省时用 `-reset-after-seconds` 推算） | 0–100 / 分钟 / Unix 秒 | `primary` |
| Codex | `x-codex-secondary-*` | 同上 | `secondary` |

- 利用率和重置时间必须**成对出现**，否则这个窗口不更新。数值不是有限数时丢弃。
- `x-codex-active-limit` 指向图片额度时（值含 `image`），这组头描述的是图片额度，整组忽略。
- 量纲遵守 `QuotaWindow` 现有注释：`UsedPercent` 固定 0–100。Claude 头是 0–1，在解析函数里 ×100，**只此一处**。

**写入**：

- 新仓储方法 `MergeQuotaWindows(ctx, endpointID, windows, at)`：在一个事务里 `SELECT quota_snapshot … FOR UPDATE`，按 key 和观测时刻合并（同一窗口只接受不旧于已存数据的观测，未出现的窗口保留；被动更新保留 `plan_type`），然后只更新 `quota_snapshot` 和 `quota_updated_at`。合并逻辑是 `vo.QuotaSnapshot.MergeWindows(ws, at)`，纯函数。
- 节流与异步按 D6。用 `util.CopyContextValues(ctx)` 加 5 秒超时，不持有请求 ctx。
- cron 主动探测是完整快照：用独立的最近探测时刻校准方案与窗口。探测缺席且不比探测新的窗口被移除；迟到的被动观测不能把它复活。长时间没有流量的账号仍靠探测更新额度。

### 4.4 A4/A5 按额度调度 + sink + 打散

**数据来源**：

- **额度**：`fillOAuthStatus` 原来只查状态列，改为同时查 `quota_snapshot`，写入 `Endpoint` 的只读投影 `OAuthQuota()`。原注释里「热路径不读额度 JSON」的取舍需要同步改写：额度 JSON 通常 <1KB，现在调度要用它。实现时如果发现端点读取有 Redis 读缓存，缓存 TTL 必须 ≤30 秒，或者在额度写入时失效。
- **sink**：新领域端口 `EndpointSink { Mark(ctx, endpointID); SunkAt(ctx, ids) map[uint]time.Time }`，实现放 `infrastructure/cache`。键 `upstream:sunk:{endpointID}`，值为 Unix 毫秒，TTL 30 分钟，用 MGET 批量读，失败 fail-open。**写入点**：`runWithFallback` 中某次尝试失败、错误能穿透到 `UpstreamError{StatusCode: 429}`、且该候选是 OAuth 端点时调用。只读订阅候选的 sink 状态。
- **在途数**：新领域端口 `EndpointLoad { InFlight(endpointID) int; Full(endpointID) bool }`，由 `transport.EndpointGuard` 实现：租约拿到时 +1，`Done` 时 -1；`Full` = 在途数 ≥ 订阅并发上限。只统计 OAuth 端点。

**额度解读**（`vo.QuotaSnapshot` 的方法，参数为调用时刻 now 和上游模型名）：

- 计入的窗口：key 不带模型后缀的窗口（`five_hour`、`seven_day`、`primary`、`secondary`）总是计入。带后缀的窗口（如 `seven_day_sonnet`）只在上游模型名（小写）包含该后缀时计入。
- 已经过了 `resets_at` 的窗口视为已重置：用量记 0，下次重置时间 = 原重置时间 + 窗口时长。
- `Used` = 计入窗口的最大用量；`Renewals` = 计入窗口按 `WindowMinutes` 从大到小排列的重置时间；`Known` = 至少有一个计入窗口。

**排序**（领域服务里的纯函数，输入是已经按 priority 分档 + 加权洗牌的候选）。对每个优先级档：

1. **尾部**：已沉底的 OAuth 候选（按沉底时间从早到晚），后面跟已用尽的 OAuth 候选（`Used ≥ 98`，按最近一次重置从早到晚）。两个条件都满足的归入已用尽。
2. **头部**：其余候选保持原有的加权顺序。只把其中的 OAuth 候选按下面的规则重排后，**填回原来 OAuth 占据的位置**（D7）。排序键依次为：
   1. **是否已满**：未满（`!Full`）的在前。这样调度会先把请求分给有空槽的账号，只有全部满了才在最优账号上排队（D11）
   2. **额度分级**：未知额度（`!Known`，跑一次就能从响应头学到额度）→ 健康（`Used < 90`）→ 偏低（`90 ≤ Used < 98`）
   3. 健康组内：逐个比较 `Renewals`（截到整小时），先重置的在前，未知的重置时间排在已知之后；偏低组内：`Used` 升序
   4. **在途数**少的在前（A5）
   5. 原加权顺序（稳定排序）
3. 档的顺序不变（priority 升序）。
4. 最后应用亲和置顶（§4.2）。现有行为是置顶到整个列表的第一位，保持不变。

阈值 90 / 98 取自 magpie（`LowShare` / `SpentShare`），放未导出常量。

**可观测**：`llm.route.attempt` 日志增加 `quotaUsed`、`quotaKnown`、`sunk`、`inFlight`。

### 4.5 A6 订阅账号并发与 429

- `EndpointGuard` 为 OAuth 端点使用一个独立的 `Semaphore`，容量取 `upstream.oauth.max_concurrent`（默认 2，按 Pod 计），等待上限取 `upstream.oauth.queue_timeout`（默认 30 秒）；api_key 端点仍用现有的 32 / 1 秒。`upstream.bulkhead.enabled=false` 时订阅信号量一起关闭。
- 排队超时返回现有的 `BulkheadFullError`：`CanSwitchEndpoint` 会切到下一个候选，最后一个候选也超时则走现有的 503 + Retry-After 映射。
- 不需要「末位候选」标记：是否换号由 §4.4 的「已满排后」决定。并发判断用的是 Pod 内快照，两个请求同时看到同一个空槽时，后到的那个排一小会儿，可以接受。
- 槽位占到整条流读完（`BindLease` 现有语义）。Go 的 channel 发送阻塞队列是先进先出，可以满足「按到达顺序放行」。客户端断开时，排队中的请求随 ctx 取消退出。
- **429 不同账号重试**（D10）：`SendUpstreamWithRetry` 对 OAuth 端点的 429 不重试，直接返回，交给 fallback 并 sink。5xx 和连接错误的重试行为不变。

## 5. 变更面（预估）

| 层 | 文件 | 变更 |
| --- | --- | --- |
| constant | `http.go` `string.go` `upstream.go` `ctx.go` | 会话头列表、metadata 键、`affinity:v2` 与 sink 键模板、阈值与默认值、亲和票据 ctx key |
| config | `config.go` | `upstream.oauth.max_concurrent`、`upstream.oauth.queue_timeout` |
| domain vo | `quota_snapshot.go` `upstream_endpoint.go` | `MergeWindows` 与额度解读方法；`EndpointID` |
| domain aggregate | `endpoint.go` | 额度只读投影 |
| domain service | `resolver.go`（+ 新 `scheduling.go`） | `EndpointSink` / `EndpointLoad` 端口、排序纯函数、亲和粘住判定 |
| application | `usecase/affinity.go` `common.go` `recorder.go` 各 store 文件 `port.go`；`oauthquota/` | 会话头、亲和票据、sink 写入、QuotaObserver 端口与实现、头解析 |
| infrastructure | `transport/{guard,retry,upstream_log_fields,anthropic,openai}.go`；`cache/endpoint_affinity.go` + 新 `endpoint_sink.go`；`repository/{endpoint,oauth_credential}_repository.go` | 在途计数、OAuth 信号量、429 不重试、观察额度头；亲和 v2；sink；查询额度列、`MergeQuotaWindows` |
| common/resilience | `bulkhead.go` `guard.go` | 按 key 区分容量与等待时长（或由 EndpointGuard 持有第二个 Semaphore，实现者定） |
| bootstrap | `modules/repository.go` | 注入 observer、sink、load |
| 文档 | `CONTEXT.md` | 更新 EndpointAffinity；新增 SessionHeader、QuotaObservation、EndpointSink 词条 |

## 6. 配置

| 键 | 默认 | 说明 |
| --- | --- | --- |
| `upstream.oauth.max_concurrent` | 2 | 每个订阅账号每个 Pod 的最大在途请求数（两 Pod 合计约 4，低于 magpie 记录的 Codex 风控线 5～6） |
| `upstream.oauth.queue_timeout` | 30s | 订阅账号满载时的最长排队时间（受 `write.timeout` 5 分钟约束，不宜过长） |

其余（亲和阈值 1024、TTL、额度阈值 90/98、sink TTL 30 分钟、写库节流 30 秒）是未导出常量，不开配置（YAGNI）。

## 7. 验证

**单测**（`test/unit/<topic>/`，fixture 放 `fixtures/*.json`）：

- `affinity`（已有，扩充）：9 个会话头的优先级、Grok 摘要例外、128 截断、子代理键；轮内判定（3 种协议）；worth/TTL 计算表；粘住判定（stick / cold / yield）。
- `oauth_quota_headers`（新）：Claude 和 Codex 头的解析，覆盖 0–1 转 0–100、只有一半字段、非有限数、`rejected`、Codex 图片额度、`reset-after-seconds` 推算；`MergeWindows` 保留探测窗口。
- `endpoint_scheduling`（新）：混合档中 api_key 位置不变；已满的账号排在未满之后；未知额度在前；按重置时间排序；在途数打破平局；偏低在健康之后；用尽 / 沉底进尾部；api_key 不受 sink 影响；带模型后缀的窗口只对对应模型计入；已过重置时间的窗口归零；亲和不置顶用尽 / 沉底候选。
- `resilience`（已有，扩充）：订阅容量与等待时长独立于 api_key；排队先进先出；超时返回 `BulkheadFullError`；ctx 取消退出排队；总开关关闭时两个信号量都不生效。
- `llmproxy_usecase`（已有，扩充）：OAuth 端点 429 写入 sink、api_key 不写；OAuth 429 不在同端点重试；亲和票据只在成功收尾时提交，失败不提交；fallback 成功后亲和改写为新端点。

每个修复点必须配一条去掉修复后会失败的测试（code-standards 的回归约定）。

**E2E**（`test/e2e/subscription_scheduling/`）：同一个 `x-claude-code-session-id` 连发两轮，按两轮各自返回的 `X-Trace-Id` 找到本次请求的审计记录，再比较端点，不能用同模型最近两条代替；带 `x-claude-code-agent-id` 的请求在属主视图有三个 `aris_*` 标识，公开分享不返回这三个内部标识。用例从环境变量 `ARIS_E2E_OAUTH_MODEL` 读取一个由订阅端点承载的别名，未设置时 `t.Skip`。用最短 prompt，每次运行只消耗极少额度。

**上线观察**（CLS）：`llm.route.attempt` 中 `affinity=stick` 的占比，以及订阅端点 `cached_tokens` 的变化；上游页额度快照时间应接近最近一次请求时间。

## 8. 风险与待核实

1. **`session_id` 带下划线**：如果 api.lvlvko.top 前面的反向代理是 nginx，默认 `underscores_in_headers off` 会丢掉这个头，Codex 的会话识别就会静默失效。需要在测试环境用 Codex 真实请求核对；如果被丢，加一行 nginx 配置，不改代码。
2. **额度读进热路径**：每个请求的候选查询多拉一个 JSON 列。压测基线（`docs/loadtest`）要复测一次 QPS。
3. **在途数和并发上限按 Pod 计**：实际上限 = 副本数 × 配置值。扩副本时要同步下调配置。
4. **滚动发布期间**：新旧 Pod 用不同的亲和前缀，约 5 分钟内命中率下降，属于预期。
5. **响应头格式变化**：两家的头都没有公开文档。解析失败只是不更新额度，cron 探测兜底。

## 9. 调研清单中不在本文的 P1 项

| 项 | 处理意见 | 需要成栋决定的点 |
| --- | --- | --- |
| P1-7 熔断后后台探测恢复 | **建议不做**。aris 的熔断默认打开 30 秒后进入半开，再加跨端点 fallback，已经能在 30 秒级恢复；用 `/models` 探活还可能误判（列表接口通，补全接口仍然 5xx） | 是否同意不做 |
| P1-8 循环守卫 | 独立项目（B），单独写设计 | 主动干预（截断回复 / 在工具结果里注入提示 / 拒绝请求）还是只给 Session 打质量标签？干预会改动落库的对话内容 |
| P1-9 落库前脱敏 | 独立项目（C），单独写设计 | 只脱密钥类，还是连邮箱 / 手机号 / 证件号一起？存量数据不回填是否可以？ |
| P1-10 Trace 摄入 | **建议本轮不做**。#210（fcef3a0a）刚删除 agent trace 全链路，这项等于把它复活，还要新增 cobra 命令（按 commands.md 需要你明确同意） | 是否重启 Trace |

## 10. 留给实现者

- 亲和票据、QuotaObserver 在 ctx / 构造函数中的具体形态。
- `sendUpstreamHTTP` 改成方法还是增加参数。
- 日志字段的最终命名（遵守后端日志规范）。
- 排序纯函数放在 `service` 包的哪个文件，以及测试表的具体组织方式。
