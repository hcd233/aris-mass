# Aris MaaS

LLM 代理网关 + 配套管理后台。本文件是项目的领域词汇表（glossary），只定义术语，不含实现细节。

## Identity & Access（身份与访问）

**User（用户）**:
一个使用平台的自然人。通过 OAuth2（GitHub / Google）注册和登录，档案包含 Name、Email、Avatar，绑定平台第三方 ID。初始权限为 Pending，经审核升为 User 或 Admin。
_Avoid_: account, member, operator

**Permission（权限）**:
用户的四级权限体系：`pending`（待审，功能受限）→ `demo`（演示账户，只读受限）→ `user`（普通用户，可管理自身 API Key 和会话）→ `admin`（管理员，可管理所有资源和配置）。通过 `Permission.Level()` 比较等级。demo 的访问控制不走 Level 比较而走 DemoConfig 模块白名单；所有写接口按 `PermissionUser` 等级要求天然拒绝 demo。
_Avoid_: role, role group

**DemoAccount（演示账户）**:
全局单例的只读演示用户（permission=demo），供潜在用户免 OAuth 体验产品。由 admin 在用户管理页将 pending/user 账户「设为 Demo」产生（事务内替换已有 Demo，旧 Demo 回 pending，部分唯一索引保证活跃 Demo 单例，双方 JWT 缓存提交后失效）。通过登录页「以 Demo 账户继续」按钮经 `POST /api/web/v1/demo/login`（无 OAuth，IP 限流）签发 token pair；多访客共用同一账户互不影响。demo 账户的存量 API Key 在转发链路被拒绝（只读，不可调用 LLM）。
_Avoid_: guest account, trial account, sandbox user

**DemoConfig（演示配置）**:
Demo 演示行为的单行配置表（`demo_configs`，固定 ID=1）：`loginEnabled`（登录入口开关，关闭后登录页按钮隐藏且登录接口拒绝）、`modules`（开放模块白名单：dashboard/sessions/audit/upstream/trigger/monitor/cron/cron_audit；配置类数据与运行指标全量只读，无隐私问题）。demo 可读的会话由独立的 `demo_sessions` 白名单控制（admin 在 sessions 页逐条加入/移出），不存在取模抽样。读取失败 fail-closed（模块关闭、请求拒绝）。admin 经 `PATCH /api/web/v1/demo/config` 修改；任意登录用户可读（前端渲染 demo 导航用）。
_Avoid_: demo settings, showcase config

**ProxyAPIKey（代理密钥）**:
用户签发的 API Key，用于通过网关转发 LLM 请求。每个用户有配额上限（`APIKeyQuota`），配额检查与签发按用户加分布式锁（`apikey:issue:{userID}`）串行化，防止并发超额。密钥值（`APIKeySecret`）仅在创建时明文返回一次，后续只展示脱敏后字符串。属于某个 User；鉴权时从请求头提取，先查 Redis 鉴权缓存（`auth:apikey:<sha256 摘要>`，30s TTL，命中时零 DB 查询），未命中再回源数据库比对。吊销成功后立即删除对应鉴权缓存，未吊销场景下缓存最迟 30s 过期。
_Avoid_: api key, credential, token

**OAuthProvider（OAuth 平台）**:
支持的第三方 OAuth2 登录平台，当前为 GitHub 和 Google。用户通过任一平台提供的 OAuthUserInfo（id、name、email、avatar）完成注册或登录绑定。登录发起时生成一次性 state（格式 `provider:<platform>:<hex>`，Redis 存 10 分钟）并写入 HttpOnly/SameSite=Lax 浏览器绑定 Cookie（`aris_oauth_state`，路径 `/api/web/v1/oauth2`）；回调必须同时满足 Cookie 与 state 常量时间比对一致、state 平台前缀与请求平台一致、Redis 中 state 仍有效，防止登录 CSRF 与平台混用，回调结束后清除该 Cookie。
_Avoid_: social login, sso provider

**TokenPair（令牌对）**:
OAuth2 完成后下发的 JWT 访问令牌对，含 AccessToken（短时效，用于 API 鉴权）和 RefreshToken（长时效，用于静默续期）。通过 `jwtAuth` Security Scheme 注入中间件鉴权链路。
_Avoid_: jwt token, session token

## LLM Proxy（LLM 代理）

**Endpoint（上游端点）**:
一个上游 LLM 服务连接配置，包含名称、OpenAI / Anthropic / Google 的 Base URL、共享 API Key，以及各接口（OpenAI Chat Completion / OpenAI Response / Anthropic Message / OpenAI Decision）的支持标记。归属某个 User（多租户隔离），通过 `EndpointResolver` 按模型别名在当前用户的配置范围内解析出目标端点。管理后台对所有 user 级用户开放自管；admin 可查看全量并按用户名过滤、代建。每个端点带 `visibility`（见 EndpointVisibility）：private 仅归属者与 admin 可见，public 对全体登录用户只读可见、可调用。
_Avoid_: upstream, provider, backend

**EndpointVisibility（端点可见性）**:
Endpoint 上的可见性属性：`private`（默认，仅归属者与 admin 可见）/ `public`（全体登录用户可见只读、可调用）。只有 admin 能创建或把端点改成 `public`，且公开端点归属固定为操作者本人（不代建）；普通用户自建端点恒为 private。普通用户对公开端点与其模型的写操作由租户 scope 天然拒绝（表现为 not found）；admin 被降级为普通用户后同样不能维护自己名下的公开端点（命令层 `IsAdmin` 守卫）。
_Avoid_: is_public, shared flag

**PublicEndpoint（公开端点）**:
`visibility = public` 的 Endpoint，其名下 Model 随之公开。普通用户调用公开模型仍消耗自己的 API Key 配额，但上游鉴权使用端点配置的共享密钥，因此消耗 admin 的上游额度/订阅。解析优先级：自有租户命中即完全用自己，未命中才回退公开池（公开池无条件生效，不受 `gateway.shared_pool_fallback` 控制）；存量 `user_id = 0` 共享池是另一套过渡机制，只在公开池也未命中时兜底。
_Avoid_: shared pool, public pool

**Model（模型别名）**:
一条将对外别名（`alias`）映射到上游真实模型名的记录，归属于某个 Endpoint，其用户归属继承该 Endpoint（model.user_id = endpoint.user_id）。唯一性按 `(user_id, alias, endpoint_id)` 判定：不同用户可各自配置同名别名互不干扰。OpenAI / Anthropic `/v1/models` 只返回当前 API Key 所属用户启用的别名；转发解析同样只在用户自己的配置范围内进行。模型可见性继承所属端点：公开端点下的模型对所有登录用户可见（`/v1/models`、CLI 导出、Web 列表同口径），普通用户只读。
`Pricing`（见 ModelPricing）随聚合装配，未配置定价的模型不产生估算费用。
_Avoid_: model mapping, model route, alias record

**EndpointAlias（端点别名）**:
客户端请求中暴露的模型名。与上游实际模型名分离：`alias` 是客户端看到的（如 "gpt-4"），`upstream_model` 是向上游真正发送的名称（如 "gpt-4-turbo-2024-04-09"）。
_Avoid_: model name, exposed name

**UpstreamCreds（上游凭证）**:
调用上游 LLM 所需的 BaseURL 与 APIKey。由 EndpointResolver 根据请求协议（OpenAI / Anthropic / Google）从 `Endpoint` 表取对应协议的 Base URL + 共享 API Key 组合而成，与 `Model`（上游真实模型名）一同返回给 UseCase。
_Avoid_: connection info, auth config

**SubscriptionCredential（订阅凭据）**:
Claude Code / Codex 订阅账号经 OAuth 授权得到的 access + refresh token 组合，密文存 `endpoint_oauth_credentials`（AES-256-GCM），与 Endpoint 一对一。运行时 access token 由 OAuthTokenProvider 按需刷新后注入 `vo.UpstreamEndpoint.APIKey` 字段——该字段的语义是「最终鉴权凭据」，api_key 端点放上游密钥、订阅端点放 access token，两类端点共用同一转发链路。运行时 access 缓存（Redis `oauth:access:{endpointID}`）同样以同一把凭据密钥加密（解密失败按未命中回退 DB）；刷新与落库脱离请求生命周期（客户端取消不会丢掉轮换后的 token），拿不到刷新锁时沿用未过期的旧 token。凭据状态（`active` / `reauth_required`）与额度快照走独立只读投影，token 永不出现在管理端接口与日志中。
_Avoid_: oauth token, api key, access key

**ProtocolType（协议类型）**:
既有四种上游 LLM 协议：`openai-chat-completion`（OpenAI Chat Completions）、`openai-response`（OpenAI Response API）、`anthropic-message`（Anthropic Messages）、`openai-decision`（OpenAI Decision API）。决定请求的序列化/反序列化方式和传输通道。网关支持跨协议转换（如 OpenAI 接口调用 Anthropic 上游），但 **Decision 仅支持原生转发**：predicate/choice/score 在 Chat/Anthropic 协议中没有等价语义。
_Avoid_: provider type, api type

**DecisionAPI（决策接口）**:
OpenAI `POST /v1/decisions`。对同一 `input`（文本，或仅含文本+图片的 user 消息数组，最多 128 张图）批量回答分类/打分问题，按提问顺序返回 `answers`。问题三型：`predicate`（估算陈述为真的概率）/ `choice`（从 2~255 个选项中选择，选项值可为 string 或 bool，同文本的不同类型视为不同选项）/ `score`（按有序等级打分）；答案四态：`predicate` / `choice` / `score` / `refusal`（模型拒答，触发词 deny 拦截时也用它代答）。接口无流式形态，网关走端点声明的 `supportOpenAIDecision` 开关做原生转发，并沿用触发词 deny/omit 语义（capture 不适用）。
_Avoid_: decision completion, classify api

**EndpointResolver（端点解析器）**:
按模型别名解析出候选 Endpoint 和 Model 的领域服务。输入 `alias`，查 `model` 表收集所有关联的 `endpoint_id`，过滤 enabled 与协议能力后按 **EndpointScheduling** 排序返回有序候选（`ResolveCandidates`）；`ResolveCandidatesWithAffinity` 额外按 **EndpointAffinity** 把亲和命中的候选提到最前。查询顺序：自有租户 → 公开池（**PublicEndpoint**）→ 存量共享池（受 `gateway.shared_pool_fallback` 控制）；候选端点按模型自身归属（`model.user_id`）加 scope 读取，公开模型来自多个 admin 时各自解析到自己的端点。转发链路（usecase）按候选顺序尝试，失败且可切换时跨端点 fallback。调用方根据请求协议取对应 Base URL 并检查接口支持标记。
_Avoid_: model router, endpoint lookup

**EndpointScheduling（端点调度）**:
Model 记录（alias↔endpoint 关联行）上的调度参数：`priority`（int，数字小=优先级高，同值归同档）与 `weight`（int，>=1，同档内权重）。候选排序 = priority 升序分档 + 档内 A-Res 加权洗牌（key = rand^(1/weight)，key 大者在前）。创建时 weight=0 归 1、负数拒绝（`SetScheduling`）。
_Avoid_: endpoint priority, load balance

**EndpointFallback（跨端点 fallback）**:
转发失败（流建立前）且 `CanSwitchEndpoint`（连接错误/5xx/429/熔断打开/信号量满载/订阅凭据不可用）时切换到下一个候选端点重试。每个端点内部仍走 transport 层指数退避重试与 Guard 熔断租约。候选耗尽、不可切换或请求取消时返回最后一次错误。流交付给 handler 后即进入终局。Decision 与 Chat/Responses/Messages 共用回退逻辑。终局提交一条调用审计，实际发生的重试与切换以 **RoutingHistory** 附在同一条记录上。
_Avoid_: endpoint retry, failover retry

**EndpointAffinity（端点亲和）**:
同一对话粘在上次成功回答它的端点上，以复用上游 prompt cache。亲和键：**ClientSession** 的原生会话 ID 优先（Claude Code 子代理再拼上子代理 ID，与主对话分开），回退 `alias + NUL + 首条 user 文本` 指纹（纯 curl 单轮无粘滞）；两种来源都取 sha256 前 8 字节十六进制摘要。Redis 映射 `affinity:v2:{userID}:{alias}:{key}` → `{endpointID}|{worth}`，在调用**成功收尾**时写入（fallback 换端点成功后改写为新端点）：worth 为该次调用的缓存读写 token（OpenAI 系上游首轮按净输入计），TTL 为缓存变冷时间——写过 1h 缓存、ChatGPT 订阅、DeepSeek 官方 API 为 1 小时，其余 5 分钟。解析时只在「工具回合内」或「worth ≥ 1024」时把记录端点置顶；记录端点已用尽或已沉底（见 **SubscriptionScheduling**）时让出。判定结果（stick / cold / yield_spent / yield_sunk / miss / none）写入 `llm.route.attempt` 日志的 `affinity` 字段。读写失败 fail-open。
_Avoid_: sticky routing, session affinity

**ClientSession（客户端会话身份）**:
客户端在请求头里自报的会话 ID，按固定优先级读取第一个非空值（大小写不敏感，截断到 128 字符）：`X-Opencode-Session` → `X-Session-Id` → `X-Session-Affinity`（Pi）→ `session_id`（Codex）→ `session-id` → `X-Claude-Code-Session-Id` → `X-Conversation-Id`（WorkBuddy / CodeBuddy）→ `X-Deepseek-Harness-Session-Id` → `X-Grok-Session-Id`（与 `X-Grok-Conv-Id` 不同时是回合摘要，视为无会话）。Claude Code 子代理另带 `X-Claude-Code-Agent-Id` / `X-Claude-Code-Parent-Agent-Id`。三者写入会话 metadata 的保留键 `aris_client_session_id` / `aris_agent_id` / `aris_parent_agent_id`，供数据集把子代理会话挂回父对话。这三个标识属于内部归因，不随会话公开分享。
_Avoid_: conversation id, trace id

**QuotaObservation（被动额度）**:
订阅端点每次响应（成功或失败）的响应头里带回的额度窗口：Claude `anthropic-ratelimit-unified-{5h,7d}-utilization|reset|status`（0~1，rejected 记 100%），Codex `x-codex-{primary,secondary}-used-percent|window-minutes|reset-at`（图片额度的头整组忽略）。用量与重置时间必须成对出现才更新；相对重置时间以收到响应头的时刻为准，不以流结束时刻为准。按 key 与观测时间合并进 **SubscriptionCredential** 的额度快照（旧观测不覆盖同一窗口的新观测，部分响应不清空其余窗口），同账号、同窗口在每个 Pod 内按 30 秒节流；首次出现的其他窗口或分级变化立即写，同次响应中获准的窗口合并写入；cron 探测保留，兜底长时间无流量的账号。
_Avoid_: quota probe, usage sync

**EndpointSink（订阅沉底）**:
订阅端点被上游 429 后的标记（Redis `upstream:sunk:{endpointID}`，30 分钟，跨 Pod 共享），被标记的端点排到所在优先级档末尾。订阅端点的 429 不在同一账号上重试，直接 fallback 并沉底。只作用于订阅端点，api_key 端点的 429 行为不变。
_Avoid_: blacklist, cooldown

**SubscriptionScheduling（订阅调度）**:
`EndpointResolver` 在 priority 分档与加权洗牌之后，只在同一档内重排订阅候选并填回它们原来的位置（api_key 位置不变）：已沉底、已用尽（用量 ≥ 98%）的移到档尾；其余按「未满优先 → 额度未知 → 健康（< 90%）按最大窗口起的重置时间先后 → 偏低（90%~98%）按用量 → 在途数少」排序。额度按候选上游模型解读（`seven_day_sonnet` 这类带后缀的窗口只对对应模型计入，已过重置时间的窗口视为已重置）。每个订阅账号每 Pod 最多 `upstream.oauth.max_concurrent`（默认 2）个在途请求，满载排队最多 `upstream.oauth.queue_timeout`（默认 30s），超时走 503 + Retry-After。
_Avoid_: load balancing, quota routing

**Google 原生转发（Interactions）**：

Google API Key 端点有独立的 Google Base URL 和 Interactions 能力。网关使用调用方可见的模型别名选择 Google 原生端点，以端点密钥向上游转发 Interactions JSON 或 SSE；模型列表展示可调用的 Google 别名，countTokens 使用所选上游的分词器。这里的 Google 对话接口不是 generateContent，Google 不参与下述任何跨协议转换。

**Cross-Protocol Conversion（跨协议转换）**:
网关覆盖 9 条转发路径，包括 3 条原生路径（OpenAI Chat、OpenAI Responses、Anthropic Messages）及 6 条转换路径（Chat→Anthropic、Chat→Responses、Responses→Chat、Responses→Anthropic、Messages→Chat、Messages→Responses）。上游共享 HTTP 客户端禁止跟随 3xx（防 SSRF 绕过与鉴权头跨域泄漏），非流式响应体读取有上限（超限按错误处理），错误响应体读取截断保留；客户端鉴权头（Authorization/X-Api-Key/Cookie 等）不透传到上游。Chat→Responses 与 Messages→Responses 都以 `CompatRouteViaOpenAIResponse` 兜底（native → viaAnthropic → viaResponse，Anthropic 入口为 native → viaChat → viaResponse）。Messages→Responses 复用 Anthropic→Chat→Responses 组合转换：thinking 块在第二步丢弃，不产生 Anthropic thinking 事件；上游统一 stream=true，非流式客户端由聚合层还原完整 Anthropic Message。Chat 的 `n > 1` 仅选择原生端点，所有候选都需转换时返回参数错误。Chat→Responses 合并 system/developer 为 `instructions`，丢弃 assistant 历史的 reasoning，按历史调用的 `call_id` 区分 `function_call_output` 和 `custom_tool_call_output`，并保留 Chat 缺省 `store=false` 的语义。上游统一走 SSE，响应使用每次请求唯一的 Chat completion ID，并行工具调用按 `item_id` 分配 index，推理分段（summary part / reasoning item）之间以空行连接为单一 `reasoning_content`。流式客户端通过 `stream_options.include_usage` 订阅独立的用量帧，非流式客户端由 ChatCompletionStreamAggregator 聚合完整响应和用量。缺失终态和上游错误均按失败处理，终局审计按实际转发协议记录。
_Avoid_: protocol translation, api bridge

**AutoCacheControl（自动缓存注入）**:

仅作用于 Chat/Responses → Anthropic 的翻译路径。开关 `GATEWAY_AUTO_CACHE_CONTROL` 默认关闭；开启后在 Anthropic 请求顶层写入 `cache_control: {"type":"ephemeral"}`，由上游自动放置缓存断点。客户端已带任意 `cache_control`（顶层、system、消息块或工具）时跳过；预估前缀不足约 1000 tokens 时跳过，避免一次性短请求承担缓存写入成本。原生 Anthropic 入口不注入，由 Claude Code 等客户端自行管理。

_Avoid_: prompt cache injection, cache marker

**ModelHealthEvidence（模型不可用证据）**:

某 `(Endpoint, upstream model)` 被上游以 404 `model_not_found` / `not_found_error` 拒绝后写入 Redis 的短期证据（30 分钟，key 含端点 ID 与模型摘要）。解析候选时把有证据的候选稳定排到末尾；全部候选都有证据时保持原顺序（fail-open）。同一组合任一次成功即清除。后台 `ModelHealthProbeCron` 每 10 分钟只对已有证据的 api_key 端点发起 `max_tokens=1` 最小请求复验：2xx 清除、404 刷新、其他保持；OAuth 订阅端点不做主动探测，避免消耗订阅额度。证据不是熔断，不改变 429/5xx 熔断状态。

_Avoid_: breaker, cooldown, blacklist

**ModelCapabilities（模型能力）**:
模型支持的输入模态集合，持久化为 `Model` 表 `capabilities` 列（text 列 + serializer:json，如 `["text","image"]`），成员为已知枚举 `InputModality`（`text` / `image` / `pdf` / `video` / `audio`，枚举序即规范输出序）。集合必须非空且包含 `text`。与 Endpoint 的协议能力（端点支持哪些 LLM 接口协议）是不同概念：前者描述模型能接收的输入模态，后者描述端点能讲什么协议。管理页以五枚 chips 多选配置（`text` 锁定不可取消）、徽标展示；ClientConfigExport 据此生成 OpenCode `modalities.input`（含 `image` 时附 `attachment: true`）与 Pi `input` 数组。存量行默认 `["text"]`。
_Avoid_: model features, model flags

**ModelReasoningEfforts（模型推理强度档位）**:
模型可接受的推理强度档位集合，持久化为 `Model` 表 `reasoning_efforts` 列（text 列 + serializer:json，默认 `[]`），成员为已知枚举 `ReasoningEffort`（`none` / `minimal` / `low` / `medium` / `high` / `xhigh` / `max`，枚举序即由弱到强的规范输出序，保存时去重并按此排序）。空集合表示**未配置**（不等于「不支持推理」）。来源：「从 models.dev 获取规格」一并导入 v2 模型级 `capabilities.reasoning.effort`（toggle / budget_tokens 不消费），也可在模型弹窗以七枚 chips 手选；不批量回填存量模型。`aris model export` 仅在已配置时写入：OpenCode 写 `reasoning: true` + 每档一个 `variants.<effort>.reasoningEffort`，并把内置变体（low/medium/high/max）中不支持的标 `disabled`；Pi 写 `reasoning: true` + `thinkingLevelMap`（支持档同名透传、其余 `null` 隐藏，`off` 仅在支持 `none` 时映射为 `none`）；DSH 覆盖 `reasoningEfforts`（`off` 恒在首位，支持 `none` 时为 `none`、否则 `null` 即不传参），未配置时保留手写值；Codex / Claude Code 只有全局推理强度，不写。

**ModelPricing（模型定价）**:
挂在 Model 上的计费配置：币种（固定 USD，空=未计价）+ 定价规则表。价格单位为「每 1M tokens 的微单位」（1e-6 货币单位，int64 入账，禁浮点）。`currency` 为空 ⇔ 规则为空 ⇔ 未计价（审计 cost 记 NULL）；`currency` 非空且四价全 0 ⇔ 免费模型（审计 cost 记 0）。已计价模型的成功调用按用量估算费用；原生 OpenAI Chat 断流且已有用量时也保留估价，仍记为失败。无价或缺少可计量数据不能视为免费。
_Avoid_: price config, billing config, rate card

**PricingRule（定价规则）**:
一条「可选时段条件 + 可选上下文区间条件 + 四类单价（输入/输出/缓存创建/缓存读取）」的计价规则。缓存创建分 5m/1h 两档（Anthropic 双 TTL）：`cache_creation_price` 为 5m 档价兼作 1h 未配置时的回落价，`cache_creation_1h_price` 可选（0=回落 5m 档）；Responses 的 30m/12h 写入价分别可选（省略回落通用价、显式 0 免费）。多条组成规则表，**数组顺序 = 匹配优先级（第一命中）**，且任意 prompt 有价可依：要么恰含一条无条件默认规则，要么无时段规则的上下文区间从 0 连续覆盖（末档可有界，上界=模型上下文）。计价按整段跳档：命中哪条规则，全部 token 按该规则单价计。
_Avoid_: price tier, rate rule

**TimeWindow（时段窗口）**:
定价规则的时段条件：`[start, end)` 半开区间（HH:MM），`end < start` 表示跨午夜；`days` 为空=每天、成员 1=周一…7=周日（按调用时刻在窗口时区下的周几判定）；`timezone` 为 IANA 时区名（默认 UTC）。多窗口为 OR 关系。
_Avoid_: schedule, time slot

**ContextTier（上下文区间）**:
定价规则的上下文条件：按本次调用的 prompt 总 token（净输入 + 缓存创建 + 缓存读取，四维互斥）落档，`context_min ≤ promptTokens < context_max`（`context_max=0` 表无上限），**整段跳档**（不做累进分段）——与 Gemini/Claude 官方分档口径一致。全不命中时回落最高档（末档延伸语义，与 models.dev「该档起及以上」同口径），计费永不落空为零价。
_Avoid_: context pricing, token bracket

**TokenAccounting（Token 入账口径）**:
审计的四维 token 是净输入、输出、缓存写入、缓存读取。净输入加缓存写入和读取等于上游口径的输入总量。OpenAI Chat 从 `prompt_tokens` 扣除缓存读取，Responses 从 `input_tokens` 扣除缓存读取和写入。Anthropic 官方 `input_tokens` 已是净输入，DeepSeek 风格 `prompt_cache_hit_tokens` 与 `prompt_cache_miss_tokens` 成对出现时按包含关系扣减。缓存写入总量另带 Anthropic 1h 明细或 Responses 12h 明细。短档等于写入总量减长档，仅收到写入总量时归短档。2026-10-07 17:05 UTC 之前的 48,059 条 OpenAI 系存量行已于 2026-11-03 回填缓存读取后的净输入。费用列始终保留请求时的快照。
_Avoid_: token fields, usage mapping

**EstimatedCost（估算费用）**:
一次模型调用的费用估算（`model_call_audits.cost_micro`，微单位，NULL=未计价）。按调用时刻与 prompt 总 token 匹配定价规则，各项按「单价 × tokens / 1e6 四舍五入」求和。Anthropic 写入使用规则的 5m/1h 价。OpenAI Responses 使用命中规则的 30m/12h 价；未配置的档位回落通用写价并标为参考。请求时快照费用及 `pricing_currency`，统计按币种聚合。
_Avoid_: cost, billing amount, charge

**SpecPrefill（模型规格导入）**:
按 `upstream_model` 去除首尾空白、区分大小写精确匹配 models.dev v2 全量目录。`GET /model/spec/prefill` 返回唯一来源及可用规格（上下文、最大输出、输入模态、推理强度），独立返回标准文本价。`specIssues` 中的项保留原值。缓存写价仅使用明示的数字或 5m/1h、30m/12h，短档兼作通用价。上下文 `gt N` 从 N+1 起、`gte N` 从 N 起，按输入输出下界并集展开连续区间，末界取规格。每档按源顺序逐字段应用所有命中的覆盖；普通和显式缓存各自继承后再核对。重复定价键、冲突或无法无损表示的价格拒绝导入。无法表达或缺价时整组省略 `pricing` 并提供 `pricingIssue`，不跨渠道补价。两个按钮只更新各自草稿，须另行保存；未命中和服务不可用均不覆盖。
_Avoid_: price import, auto pricing, autofill

**ConfigMissing（配置缺失检测）**:
模型配置健康标记（聚合方法 `MissingConfig`）：`pricing`（未计价，`pricing_currency` 为空；免费模型不算）与 `spec`（未填规格，`context_length` 为 0）。`model/list` 与 `upstream/list` 响应项携带 `config_missing` 数组，前端以徽标展示并可「仅看缺失」筛选（`missingOnly` query 参数，SQL 级过滤保分页语义）。补齐动作复用 SpecPrefill 按钮与定价弹窗。
_Avoid_: config health, incomplete model

**EndpointAuthType（端点认证类型）**:
`api_key`（默认，存量全部）与 `oauth_anthropic` / `oauth_openai`（订阅账号）。订阅端点的连接字段（baseURL/能力标记）是服务端固定值，Update 路径不可修改（`oauth endpoint connection fields are immutable`）；凭据为 **OAuthCredential**。订阅端点的协议入口受能力矩阵约束：oauth_anthropic 支持 Messages 原生与 Chat/Response 跨协议转换，oauth_openai 支持 Responses 原生（必须 `stream=true`，非流式请求经候选过滤回落到 api_key 端点，Codex CLI/IDE 均为 Responses 流式）与 Chat→Response 跨协议转换（Chat 客户端流式/非流式均可，非流式由网关聚合上游 SSE）。
_Avoid_: auth mode, credential type

**OAuthCredential（订阅账号凭据）**:
订阅端点的一对一凭据（`endpoint_oauth_credentials` 表）：access/refresh token 以 AES-256-GCM 密文存储（密钥 `OAUTH_CREDENTIAL_KEY`，hex 64 字符，缺省时读写 fail-closed；密钥丢失 = 全部订阅账号需重新授权），并含账号标识、邮箱、订阅类型与状态（`active` / `reauth_required`）。刷新被上游以 `invalid_grant` 拒绝时标记 `reauth_required`（只认该错误码：token 端点经 WAF/Cloudflare 返回的 401/403 不视为凭据失效），该端点即从解析候选中剔除（fail-closed），由 fallback 切备选端点；重新授权（reauth）恢复，并同步刷新账号标识/邮箱/套餐（换账号重新授权后 `chatgpt-account-id` 等身份头随之更新）。token 字段永不出现在任何 API 响应与日志中。
_Avoid_: oauth token, subscription credential

**OAuthFlow（授权流记录）**:
授权发起时生成的一次性记录（Redis `oauth:flow:{state}`，TTL 10 分钟）：state → {userID, provider, PKCE verifier}。用户在官方页面完成授权后回贴 code（Claude 为 `code#state` 页面文本；Codex 为完整回调 URL），回调兑换即取即删（GetDel）防重放；verifier 只在服务端流转，绝不随授权链接下发。
_Avoid_: oauth session, pending auth

**QuotaSnapshot（订阅额度快照）**:
订阅窗口用量快照（`windows`：Claude five_hour / seven_day / seven_day_sonnet；Codex primary / secondary），由额度维护 cron（`OAuthMaintenanceCron`，每 10 分钟扫 active 凭据，单账号 30 分钟节流）或手动探测接口（`/endpoint/oauth/probe`）写入。仅展示与监控用途，不参与调度决策（限额耗尽由上游 429 + 现有 fallback 兜底）。
_Avoid_: usage snapshot, quota cache

**SubscriptionUpstream（订阅上游特化）**:
OAuth 端点的转发特化（transport 层 `oauth_upstream.go`，最小必要集）：Claude 侧删除透传 x-api-key（防 aris 密钥泄漏给上游）、覆盖 Authorization、**合并** anthropic-beta（不丢客户端 beta）、伪装官方 CLI UA，body 前置 Claude Code 身份块并补 metadata.user_id；Codex 侧补 chatgpt-account-id / originator / UA / accept，强制 `store=false`、`stream=true` 并清理上游不接受字段，`reasoning` 恒发送且缺省补 `summary=auto`（effort=none 除外；不带 summary 上游不回推理摘要），include 恒含 `reasoning.encrypted_content`。access token 由 **OAuthTokenProvider** 注入（请求路径按需刷新：3 分钟提前量 + Redis 锁 + 双检），OAuth 端点的熔断/隔离键使用稳定身份 `oauth:{endpointID}`（token 轮换不重置熔断状态）。被上游拒绝时按设计文档 §4.3 差异清单增量补。
_Avoid_: oauth mimic, upstream patch

**SubscriptionProxy（订阅代理出口）**:
由服务端 `OAUTH_SUBSCRIPTION_PROXY` 配置、供所有 Codex 和 Claude 订阅端点共用的网络出口。授权码兑换、令牌刷新、额度探测和模型请求均通过该出口。未配置时订阅请求直连。已配置的代理连接失败时，该次上游请求失败。

**Playground（模型调试台）**:
Web 端内置调试入口（`POST /api/web/v1/playground/chat`，JWT、权限 ≥ user，demo 天然拒绝）：复用 OpenAI Chat 契约走 LLM 转发全链路（别名解析、跨协议转换、Guard、触发词），调用须经 query `apiKeyID` 指定**本人名下**的 API Key：审计按该 Key 归属（与 `api_key_id` 口径的审计/成本视图一致），请求数与 token 两个令牌桶与 `/api/openai/v1` 共用该 Key 的配额；**仅落审计不落会话**（注入 `CtxKeySkipStore`，与 Trigger omit 共用同一存储分流机制）。前端 `/playground` 页把**模型别名与计费 Key 的选择放进输入区**（不设参数侧栏；无 Key 时引导创建），采样参数固定不暴露（temperature 0.7、max_tokens 64834、stream 恒为真），支持多轮消息编辑、SSE 流式渲染（助手消息带模型 icon 与模型名，并折叠展示上游思考内容 `reasoning_content`）与中途停止。
_Avoid_: model tester, debug console

**ClientConfigExport（客户端配置导出）**:
由 `aris` CLI 的 `aris model export` 实现（早期 Web 管理后台的纯前端导出能力已移除）：行内向导先选模型，再选 harness（OpenCode / Claude Code / Codex / Pi / DSH / Qoder / MiniMax Code）。`/` 按别名和真实上游名过滤，真实名与模态只在焦点详情中显示。协议是客户端调用网关的格式，不指定上游。Codex 固定 Responses，Claude Code 固定 Messages；其余目标首次默认 Chat Completions，可选 OpenAI Responses 或 Anthropic Messages。按本地连接分别沿用现有协议，不按别名猜测；切换协议或 DSH 清单删除未选模型时须显式 y/Y 授权，直接回车返回。预检失败或取消不写文件；提交按文件备份 `.bak`、`0600` 原子替换，跨文件不保证原子性。Qoder 同时处理已存在的国际版与国内版配置：协议不同时可分别保留，匹配到多个连接时按路径与 ID 消歧。OpenCode 支持 `provider/npm` 和 `providers/package` 两种配置，保留配置代际。
MiniMax Code 使用数据目录下的 `config.yaml`（按 `MINIMAX_DATA_DIR` → `MAVIS_DATA_DIR` → `~/.minimax` 解析）。在 `custom_provider` 下识别同一网关的协议与 provider；非标准 ID 的 Responses / Messages 连接不能自动接管，必须明确选择。按别名合并所选模型，标记 `configuration_source: manual`，更新长度、输入模态和已配置的 `thinking.effortOptions`，保留未下发的手写档位、手写名称、其他模型及 `defaultModel`。
_Avoid_: config generator, setup wizard, integration script

**ClaudeCodeModelTier（Claude Code 模型档位）**:
Claude Code 通过别名解析模型的三个档位：`opus`（最强推理，主任务与计划模式，对应 `ANTHROPIC_DEFAULT_OPUS_MODEL`）、`sonnet`（均衡，日常编码与 opusplan 执行，对应 `ANTHROPIC_DEFAULT_SONNET_MODEL`）、`haiku`（快速廉价，后台与子任务，对应 `ANTHROPIC_DEFAULT_HAIKU_MODEL`，已取代废弃的 `ANTHROPIC_SMALL_FAST_MODEL`）。导出时每档独立从模型别名中选取、可留空，留空档位不写入对应环境变量。上下文窗口不是 per-model 字典（与 OpenCode 不同），Claude Code 内置各模型的窗口大小；当某档选中模型的 `contextLength` 达到 1M 时，导出会在别名后追加 `[1m]` 后缀以启用 1M 上下文（Claude Code 转发上游前自动剥离该后缀）。
_Avoid_: model level, model size, model class

## Session & Conversation（会话与对话）

**Session（会话）**:
一次完整的 LLM 交互聚合：由 Proxy Capture 沉淀，包含多个 Message（消息）和 Tool（工具调用）。归属于某个 API Key Owner。支持人工评分（`SessionScore`，范围 1-5）。可被分享（`SessionShare`）给未登录用户查看；软删除会话时同步失效会话元信息缓存并清理其全部分享链接（避免删除后仍可经缓存/分享读取）。会话列表支持按消息数区间筛选：固定边界桶（0-10 / 11-50 / 51-100 / 101-200 / 201-500）+ 当前时间范围最大消息数为动态上限的末桶。
_Avoid_: conversation（"Conversation" 用于其他语境不可混用）, chat, thread

**Agent 工具评测**：
只统计在选定时间窗内创建、截止前最后更新且消息完整的活跃会话，按首轮 AgentHarness 归组。相邻的用户提问合成一个输入段，工具结果不是提问；每段调用数分位数包含零调用段，但不纳入没有助手回复的输入段。一条助手消息发起的全部工具调用为一批。忽略中间工具回传、但不跨输入段，连续引用相同工具请求消息记为重复。回传按批核对数量；等量时再比编号（无序、保留重数）。仅衡量结构完整性，不表示执行成功与否。计算窗口与回执匹配均限定到单个会话，最后按来源从全部有效输入段重新计算分位数。

**AgentHarness（来源 Agent Harness）**:
会话与调用流量的来源客户端类别（DSH / ZCode / Pi / Codex / Claude Code / OpenCode / Other）。**不是持久化字段**：由会话创建时固化的原始 User-Agent（`sessions.client_ua`）与 **HarnessRule** 表现算得出，因此改规则后历史数据自动重标、无需回填。会话的 harness 取**首轮**语义（合并同组会话时 `client_ua` 不前滚），归因稳定不随最近一次请求漂移。命中不到任何规则（含空 UA、SDK 直连、curl）一律归 `Other`。仅用于展示与统计，永不参与鉴权、计费或路由（UA 可伪造）。
_Avoid_: client type, agent name, source tag

**HarnessRule（Harness 规则）**:
`agent_harness_rules` 表里的一条「UA 前缀 → harness 名称」映射：`pattern`（小写前缀，拒绝 LIKE 通配符与反斜杠）、`name`（展示名，`Other` 为保留名）。**规则之间没有先后关系**：多条规则同时命中时取**最长前缀**——两条能命中同一 UA 的前缀必有一条是另一条的前缀，故长度严格可比、归属唯一，规则表不需要排序字段。由 admin 后台维护，**运行时可改且不缓存**，改完下一次查询即生效；硬删除后历史数据回落 `Other`。会话筛选、会话展示、调用量走势图三者共用这一份规则（SQL 用标量子查询按 `length(pattern)` 降序取一条，与 Go 侧 `MatchRule` 同语义）。
_Avoid_: harness mapping, client rule, ua rule

**Message（消息）**:
一次 LLM 请求/响应中的单条消息。`messages` 按内容寻址，捕获时不覆盖已存正文。新助手记录使用 `a2:` 存储摘要，保留工具编号、参数原文和推理形态；未归属历史按 API Key 隔离。只有实际输出使用本轮模型，历史在同一 Key 的连续前缀中核实，旧摘要需复查正文，无法确认则留空。纯历史采集没有本轮输出。
_Avoid_: chat message, prompt, response

**UnifiedMessage（统一消息体）**:
网关自定义的协议无关消息结构。Content 为 UnifiedContent（支持 text 或多模态 parts），额外包含 ReasoningContent（推理内容）、ToolCalls、ToolCallID、Refusal，以及压缩相关字段（RawContent / CompressionStrategy）。是 Message 表 JSON 列的持久化格式。
_Avoid_: message dto, generic message

**Blob（图片存储记录）**:
message 中一张图片的存储记录（`blobs` 表），以**原始字节**的 sha256 唯一标识、全局只存一份。新图先持久化为 `pending`，成功后才可由 message 引用。上传池或定时任务负责压缩及补传。上传成功转为 `uploaded` 并清除数据库内的图片字节。超过重试上限为 `failed`。无法压缩到 2MB 内为 `unprocessable`，原图可导出，详情页只返回元数据。清理任务持久记录候选，确认无 message 引用后转为 `deleting`，对象删除成功后再删除记录。
_Avoid_: attachment, file, asset

**ImageRef（图片引用）**:
message 中已外置图片的引用形态 `aris-blob:sha256:<hex>`，替换原来的 base64 data URI，附带 `image_mime` / `image_size` 供展示（新图在上传完成前就已替换，此时是原图的值）。引用只能由服务端外置图片时生成：客户端请求或上游响应里自带的 `aris-blob:` 引用在落库前一律降级为文本部分，否则持有者可凭"本会话引用了该图"读取他人图片。"会话是否引用某图"只认 `image_url` 部分，文本中的同名字符串不算。checksum 计算时 data URI 与引用形态统一映射为 sha256，二者算出同一 checksum；用户自带的外部 http(s) 图片链接不外置、原样保留。
_Avoid_: image url, blob url, signed url

**Tool（工具调用）**:
LLM 发起的工具（函数）调用记录。含 ToolCallID、调用参数、执行结果。内容寻址去重（checksum），不可变。通过 `Message.ToolCalls` 关联到对应消息，执行结果以 `role=tool` 或 `role=user + tool_call_id` 的消息形式回传。
_Avoid_: function call, tool use, tool result

**SessionScore（会话评分）**:
用户对会话的人工评分（1-5 整数），nil 表示未评分。评分时间由 `scored_at` 单独记录，修改或删除评分不推进会话 `updated_at`，不改变 Harness 的历史截止窗口。幂等：重复评分覆盖之前的值。由 Session 聚合的 `UpdateScore` 方法管理。
_Avoid_: quality score, rating, feedback score

**SessionShare（分享链接）**:
用户将会话内容分享给未登录用户查看的机制。基于 UUID 分享标识，存储在 Redis（默认 24h 过期，支持 1d/7d/30d/never/custom），无鉴权但基于 IP 限流。通过反向索引 `session_shares:{sessionID}` Set 做重复分享校验；创建分享经 Lua 脚本原子完成重复校验、占位与双索引写入，并发创建只有一个成功。删除分享链接会清理该会话的全部残留分享；会话删除时清理其全部分享；列表查询会顺带把失效的 ZSET 成员清理掉。
_Avoid_: share link, public link, shared session

**APIKeyOwner（会话所有者）**:
Session 的归属，由 `api_key_id` 唯一确定（值对象 `vo.APIKeyOwnerID`），来自鉴权中间件注入的 `CtxKeyAPIKeyID`。用于权限校验：用户只能访问其名下 API Key ID 对应的会话。`api_key_name`（值对象 `vo.APIKeyOwner`）仍保留，但**仅用于展示与审计可读性，不参与鉴权**——名称只在 `(user_id, name)` 维度唯一、可跨用户重复，按名称判定会导致越权。`api_key_id = 0` 表示归属未知（2026-07 前后的存量会话），仅 admin 可见。
_Avoid_: owner name, api key identifier

## Model Call Audit（模型调用审计）

**ModelCallAudit（模型调用审计）**:
每次 LLM 模型调用的完整审计记录。由审计聚合根 `RecordCall` 工厂方法构造，包含：API Key ID、Model ID、模型名、协议（入口/上游）、Endpoint、token 四维统计、延迟两段（首 token / 流式持续）、调用状态、User-Agent、Trace ID。通过异步任务 `ModelCallAuditTask` 经由协程池写入，不阻塞响应。
_Avoid_: model call log, usage record, api audit

**RoutingHistory（路由过程）**

模型调用审计中按顺序记录的路由动作，包含失败端点、可公开的失败分类、已收到的 HTTP 状态、耗时、重试退避或切换目标。同端点重试记录退避前的请求耗时，切换记录该端点的整体耗时。每次调用保留前 16 次动作和省略数，终局使用审计行本身的端点及状态。

**TokenBreakdown（Token 统计）**:
模型调用的 token 用量四维统计包含 Input（净输入）、Output（输出）、CacheCreation（缓存写入）和 CacheRead（缓存读取）。缓存写入总量下可存 Anthropic 1h 或 Responses 12h 明细。
_Avoid_: token usage, token count, usage stats

**CallLatency（调用延迟）**:
模型调用的两段延迟：FirstToken（首 token 延迟，非流式 = 总延迟）、Stream（流式传输持续时间，从首 token 到流结束；非流式 = 0）。
_Avoid_: response time, latency, duration

**CallStatus（调用状态）**:
模型调用的结果状态，含 UpstreamStatusCode（200=成功，>0=HTTP 状态码，-1=连接错误，0=未知错误）和 ErrorMessage（错误信息）。ErrorMessage 也可能承载非错误标注：capture 触发词命中时写入 `capture context by trigger word: ...`，IsError 将其排除，不算失败调用。
_Avoid_: response status, call result

**CacheCostStatus（缓存费用可信度）**:
单次调用的缓存费用快照状态：`comparable`（用量与价格完整，可参与净节省）、`reference`（回落通用写入价或写入时长未知，仅供参考）、`incomplete`（分档冲突/越界，仅保留非负统计）。空值表示旧记录或未计价。只有 comparable 行保存无缓存输入基准 `cost_uncached_input_micro`。

**Cache Savings（缓存净节省）**:
按业务模型 ID 或端点名称快照、币种分组的区间统计：无缓存基准 B（全部输入按普通输入价只舍入一次）、含缓存输入费用 A（净输入+缓存读+缓存写）、净节省 S=B−A（允许负值）、区间节省率 ΣS÷ΣB、覆盖率 可比成功数÷全部成功数。缺失、未计价、参考价样本只进入覆盖率分母。

**Granularity（聚合粒度）**:
审计数据按时间窗口聚合的粒度：`minute` / `5minute` / `10minute` / `30minute` / `hour` / `4hour` / `day` / `week`。用于仪表盘的时序图和时间范围选择。前端按「桶数 ≤ 200」取最细档（1h→minute、24h→10minute、7d→hour、30d→4hour），避免长区间只剩个位数个点、曲线被抹平。`minute/hour/day/week` 走 `date_trunc` 日历截断，其余定宽档走 `date_bin` 以 Unix 纪元为原点（UTC 下与整点 / 零点对齐）。
_Avoid_: interval, time unit, bucket size

## Trigger Words（触发词）

**Trigger（触发词）**:
管理员配置的词表条目（2026-08-15 由「敏感词 Blocked Words」全量更名而来：表 `trigger_words`、路由 `/api/web/v1/trigger`、Redis key `trigger:*`）。每条记录一个 `word`（触发词内容）、`action`（命中处理动作）和 `hitCount`（命中次数）。通过 Aho-Corasick 自动机做 O(n) 子串匹配，全文扫描（含 system prompt）。三种 action：`deny` 命中即拦截（返回 HTTP 200 + 协议原生 content_filter/refusal 消息）并在审计中记为失败调用；`omit` 照常转发但不落库 session/message/tool（审计照常，按上游真实结果记录）；`capture`（2026-08-15 新增）保存触发消息之前的对话历史至 session（无 assistant 回复、不保存触发消息本身）、不请求上游、返回固定回复（`Context saved.` / 无历史时 `No conversation history to save.`，stream 跟随请求参数按协议 SSE 吐出），审计按成功（200）记录，命中词只写入非错误标注。capture 仅当触发词位于「最后一条 role=user 且无 tool_call_id 的消息」时生效，只出现在历史消息/system 中不触发。混合命中优先级：deny > capture > omit；同请求同时命中 omit 与 capture 词且 capture 词未落在最后一条用户提问（未短路）时，capture 的上下文保存照常执行（保存最后一条用户提问之前的历史）、omit 的跳过存储照常生效、请求照常转发（两个逻辑都跑，不短路打断对话）。
_Avoid_: blocked word, ban word, forbidden term, sensitive word

**TriggerService（触发词服务）**:
管理 AC 自动机生命周期的领域服务。启动时从 DB 加载所有活跃触发词构建自动机；增删触发词后经 Redis Pub/Sub（`trigger:changed`）+ 版本号轮询（`trigger:version`）热更新（`sync.RWMutex` 保护）；提供 `Check(text) []uint` 与 `DenyIDs` / `OmitIDs` / `CaptureIDs` 动作过滤。命中计数先递增 Redis（`trigger:hit:{id}`），再由 cron 定时同步回 DB。
_Avoid_: word filter, content moderation, block service

## Authentication Middleware（认证中间件）

**APIKeyMiddleware（密钥鉴权中间件）**:
从 HTTP Header `X-API-Key` 提取 API Key，查数据库校验有效性，将 UserID、APIKeyID、APIKeyName、Permission 注入请求 context。未通过、不存在、已禁用时返回 401。是 LLM 转发链路的主鉴权方式。
_Avoid_: key auth, api key check, credential middleware

**JwtMiddleware（JWT 鉴权中间件）**:
从 `Authorization: Bearer <token>` 提取 Token，通过 JWT 公钥 + Redis 缓存校验。注入 UserID、Permission 到 context。用于管理后台 API（非 LLM 转发路径）。支持 refresh token 自动续期。
_Avoid_: jwt auth middleware, token validation

## Rate Limiting（限流）

**Request Rate Limiter（请求维度限流）**:
基于 Redis 令牌桶的请求频率限流中间件，每个 LLM 转发请求固定消耗 1 个令牌。可按 IP 或 API Key ID 为维度。桶耗尽时返回 429 + `Retry-After`。
_Avoid_: rate limit, throttling, qos

**Token Rate Limiter（Token 维度限流）**:
基于 Redis 令牌桶的 Token 用量限流中间件，按实际 token 用量（input + output）扣减。请求前 peek 桶（只读令牌数），请求后由 UseCase 通过 `TokenUsageReporter` 上报实际用量并扣减（deduct Lua），桶可 transient 为负。默认 1,000,000 TPM。
_Avoid_: token limit, usage cap, quota control

## Compression（消息压缩）

**Compression（请求体压缩）**:
在转发上游 LLM 前，对请求体中的 tool output 内容做确定性压缩以减少传输 token 用量。直接在 typed DTO 上 in-place 修改（非序列化 bytes 方案），每个 Locator（OpenAIChat / AnthropicMessages / OpenAIResponses）按协议特异性定位 tool output。
_Avoid_: content compression, body compression, payload shrinking

**ItemCompressionResult（压缩项结果）**:
单条 tool output 的压缩记录。含 ToolCallID（关联到存储消息）、Input（压缩前内容）、Output（压缩后内容或跳过/失败时的原始内容）、Strategy（策略名，如 smart_crusher / log_compressor / search_compressor / passthrough）、Applied（是否实际压缩）。
_Avoid_: compression record, tool output compression

**Transport Request Compression（传输请求体压缩）**:
在传输层把发往已授权上游的 JSON POST 请求体整体编码为 gzip 或 zstd，减少上行字节；由 `UPSTREAM_GZIP_REQUEST_URLS` / `UPSTREAM_ZSTD_REQUEST_URLS` 精确匹配完整 HTTPS 目标，默认关闭，收益不足、编码失败或并发满载时回退原文。与上文「Compression（请求体压缩）」不同：后者是语义级 tool output 压缩，会改变模型看到的上下文并减少 Token 计费；前者只是传输编码，不修改 DTO、会话存储、Token 统计与费用，压缩节省的字节不计入缓存净节省。
_Avoid_: content compression, token compression, prompt compression

## Training Data Pipeline（训练数据管线）

**Training Data Pipeline（训练数据管线）**:
将代理网关沉淀的会话数据转化为 SFT 训练数据集的闭环管线。治理功能（评分、去重、思维链提取、内容屏蔽）在此语境下不是"治理"而是训练数据清洗管线的组成部分：评分 = 样本质量标注，去重 = 训练样本去重，思维链提取 = 推理过程数据提取，内容屏蔽 = 脏数据过滤。
_Avoid_: data pipeline, etl, data processing

**DatasetExport（数据集导出）**:
按筛选条件（评分阈值、模型、时间范围）从会话数据生成 ShareGPT 格式 JSONL 文件的流式导出能力。一条会话对应一行 JSONL，包含多轮对话、思维链（`<think>` 标签）、工具调用和工具响应。服务端限定单会话载荷并逐批读取。支持直接写文件的浏览器逐块落盘，其余浏览器按容量上限在内存中暂存。会话用过任一所选模型即命中模型条件。
_Avoid_: data export, dataset generation, training data extraction

**ShareGPT Conversation（ShareGPT 对话记录）**:
一条 JSONL 行对应的训练样本格式。`conversations` 数组包含多轮对话（system/user/assistant/function 角色），assistant 消息的 `value` 以 `<think>{reasoning}</think>\n\n{content}` 格式嵌入推理内容，单工具调用映射为 `function_call`；并行批次用扩展字段 `function_calls` 数组保留每条调用的 `id`、名称和参数，不拆散原始轮次。工具回执对应 `function` 角色，`name` 保留原调用编号，不能以返回顺序配对。读取方需要支持这个扩展才能还原并行调用。`tools` 数组包含工具定义。
_Avoid_: training sample, sft record, conversation entry

**DatasetPreview（数据集预览）**:
导出前的统计预览能力：匹配会话数（按会话计，与导出条数一致）、消息总数、带工具定义的会话数，加上评分直方图与模型分面。用户据此判断筛选条件是否合理后再触发流式导出。
_Avoid_: export preview, dataset stats, data overview

**Facet Count（分面计数）**:
预览里评分直方图与模型列表的计数规则：统计某一维度时不应用该维度自己的条件，其余条件照常应用。所以调评分阈值时能看到被砍掉的分段，模型列表里未勾选的模型也显示「勾上会多出多少」。未评分会话在直方图里记为 0 分桶。
_Avoid_: distribution, breakdown

**SFT Style Cloning（SFT 风格克隆）**:
使用数据集导出的 ShareGPT 数据对私有小模型做监督微调（SFT），目标是让小模型学习用户偏好的回答风格和推理方式。数据格式为通用 ShareGPT，不锁定基座模型，chat template 转换在训练侧完成。
_Avoid_: fine-tuning, model training, style transfer

## Cron & Maintenance（定时维护）

**Distributed Cron Lock（分布式 Cron 锁）**:
基于 Redis SETNX 的分布式互斥锁，确保每个 cron 任务在集群中同一时刻只有一个实例执行。锁 Key 模板 `cron:lock:{module}`，带 TTL 自动过期；任务正常结束、context 取消或 panic 后主动释放锁，TTL 仅作进程崩溃兜底，避免已完成的运行阻塞下一次调度或手动触发。
_Avoid_: cron mutex, scheduled lock, scheduler lock

**SoftDeletePurge（软删除清理）**:
定时 cron 任务，遍历被软删除的 Session，提取引用的 Message/Tool IDs，与活跃 Session 引用的 IDs 计算差集后硬删除孤儿记录。避免多 Session 共享 Message/Tool 时误删。使用 `lo.Difference` 做集合运算。

**SessionDedup（会话续写合并）**:
网关把本次可见历史和实际输出保存为一条 Session 快照。在可以确认来源且消息连续时，复用历史 Message ID；分叉或来源有歧义时不强行关联。快照插入事务提交后，在独立短事务内按**（归属 API Key, 首条 Message ID）**分组（同一租户下同一对话的快照集合）做续写合并：`DeduplicateCapture` 核实当前快照与同一直系前缀链；优先保留唯一已评分行，未评分时保留最早 ID。链中两行都有独立评分时不自动合并。将最新快照的 MessageIDs、Questions、ModelIDs、Metadata 前滚到保留行，合并工具并软删冗余行，保留原创建时间和首轮客户端。首轮与对话分叉（组内无前缀关系）保留新行；重试/补发旧轮次（新快照是既有会话的前缀）只并工具、不覆盖更长快照。用第二条消息进一步缩小候选，保留短前缀；需要核对迟到的助手来源时才扩展到同一 Key 的相关候选。按 ID 顺序锁定，只在核实的单一路径中前滚，不删除无关分叉。快照合并失败保留原记录；写回和软删的所有会话（包括刚插入的新行）均失效元信息缓存。
_Avoid_: session merge, snapshot cleanup

> **为什么归属进分组键**：`messages` 表可能跨会话共享相同正文（表上无归属列），两个用户的首条消息内容+模型+工具相同时复用同一 message 行。只按首条 Message ID 分组会把不同租户的快照判成同一段对话，续写时把本轮内容写进他人的会话行。归属进键后，换 API Key 续聊各自成组、各留一行（ID 仍稳定，只是不跨 Key 合并）。

**TerminalCleanup（终态清理）**:
每小时 cron（`SessionTerminalCleanupCron`），扫描最近 24 小时内末条消息为 assistant 且带 tool_calls 的会话（对话在工具调用处中断，属不完整分支）并删除。不做前缀解析——前缀冗余由插入时去重实时处理；被删会话的 Message/Tool 引用由 SoftDeletePurge 按保留期处理。
_Avoid_: terminal session sweep, stuck session cleanup

**CronModule（定时任务模块）**:
平台所有定时任务遵循 `CronRegistryEntry` 模式注册：`SessionScore`（已废弃，原 LLM 自动评分）、`SessionSummarize`（自动摘要）、`SessionTerminalCleanup`（终态清理）、`ThinkExtract`（推理内容提取）、`SoftDeletePurge`（清理孤儿数据）。

**CronTriggerSource（触发来源）**:
cron 任务执行的触发来源枚举：`scheduled`（定时调度触发）与 `manual`（管理后台手动触发，可对 disabled 任务执行，拿不到分布式锁时忽略执行且不产生审计）。写入 `cron_call_audits.trigger_source` 列。
_Avoid_: trigger type, execution source, run source

## Agent Client（Agent 客户端）

**ArisClient（Aris 客户端）**:
独立编译的 `aris` 二进制，从 `cmd/client` 构建，包含 `init`（huh 三步配置向导：健康检查 → API Key → 保存到 `~/.aris/config.json`；旧版 `~/.aris/trace/config.json` 仅保留读取兼容）、`status`（状态面板：服务端连通性、API Key 校验、本机各 agent 配置存在性，支持 `--json`）、`model export`（模型配置导出：拉取 `GET /api/cli/v1/model/list` 后交互选模型与目标 harness，把启用模型的能力、长度与**基础档定价**（USD/1M tokens，来自服务端 `cost` 字段）写入本地配置——OpenCode 写 `cost{input,output,cache_read,cache_write}`，未计价模型整体省略该字段；Pi 写 `cost{input,output,cacheRead,cacheWrite}`，未计价回落零值（Pi 要求每个模型都有 cost 元数据）；Codex 与 Claude Code 的配置没有成本字段，不写成本；DSH 写 `~/.dsh/profiles/<profile>/cordis.patch.yml` 的 `llm-pi-ai` 条目（只替换该条目，注释与其余条目原样保留；同名模型的 `name` 缺失或仍等于 alias 时按 Title Case 派生展示名——`deepseek-v4.1-flash` → `DeepSeek-V4.1-Flash`、`mimo-v2.6-pro` → `MiMo-V2.6-Pro`，品牌惯例写法（如 DeepSeek、MiMo、GPT、GLM）查表覆盖，手写 `name` 与 `reasoningEfforts` 保留，只刷新长度与模态），并把 API Key 写进 `~/.dsh/.credentials.yaml` 的 `refs.ARIS_API_KEY`，provider 侧只留 `apiKeyEnv` 引用、不落明文）、Qoder（写 `~/.qoder/settings.json`（国际版）或 `~/.qoder-cn/settings.json`（国内版）的 `providers` 块：按网关和已确认的 `qoder-custom-<uuid>` provider 原地刷新、未命中则新建，协议、地址和鉴权方式配套更新；模型条目含 `contextWindow`/`maxOutputTokens`/`capabilities.vision`/`capabilities.thinking`——`vision` 来自 ModelCapabilities 是否含 image，`thinking` 取 ReasoningEfforts 与 Qoder 支持档位（low/medium/high/xhigh/max）的交集、过滤后为空则整体省略；顶层默认 `model` 在既有值仍保留于最终列表时不变，否则回落第一个选中别名）。重复导出时服务端列表内的同名模型整体刷新以跟随调价，用户自加的模型保留）、`version`（输出构建版本号，release 经 `-ldflags -X main.version` 注入 tag，本地构建回退 `dev`）、`update`（把自身升级到最新 release：`HEAD <releases/latest/download>/aris-<os>-<arch>.tar.gz` 从带版本号的重定向地址取 tag，下载归档时终端按总大小显示进度条（总大小未知时继续转圈，非终端不显示进度），随后校验 sha256，再以同目录临时文件 `0700` + `rename` 原子替换自身；已是最新时只提示不下载）等命令，不链接数据库、Server、lint 或 Web 静态资源。此外客户端带**使用中更新检查**：仅当 stderr 是 TTY、命令可执行、不是帮助、补全、`update`、`version`、`agent logs` 或指定了 `--json` 的命令、且当前版本可解析时，在命令执行期间后台 `HEAD` 解析最新 tag，命令结束后最多等 400ms 在 stderr 提示一行；不做本地缓存（每次实时解析，24 小时内多次发版也能提示到最新）、不自动安装，`ARIS_NO_UPDATE_CHECK` 关闭检查、`ARIS_UPDATE_BASE_URL` 覆盖更新源（镜像/测试）。支持 `darwin/amd64`、`darwin/arm64`、`linux/amd64`、`linux/arm64` 四个平台，产物发布到 GitHub Releases；`GET /install.sh` 返回的自包含脚本负责下载、校验、原子安装，并按 `$SHELL` 将安装目录 `$HOME/.aris/bin` 幂等写入 shell rc（zsh→`~/.zshrc`；bash→`~/.bashrc`，macOS 无 `.bashrc` 时用 `~/.bash_profile`；其他→`~/.profile`，写入失败仅告警不阻塞），末尾 `exec aris init --host <origin>` 进入配置向导。API Key 校验接口为 `GET /api/cli/v1/aris/client/check`。
_Avoid_: aris-cli, client tool

## Infrastructure（基础设施）

**Dig Container（DI 容器）**:
使用 `go.uber.org/fx` 管理全部依赖注入。所有 Provider（Repository、UseCase、Handler、Cache、Cron）在 `internal/bootstrap/modules/` 下按模块分组注册，由 `internal/bootstrap/container.go` 组合。使用 `fx.Module` / `fx.Annotate` 模式管理命名实例、接口绑定和分组。
_Avoid_: di container, dependency graph, ioc container

**Request Trace（请求追踪）**:
应用入口为请求生成 `X-Trace-Id`，后端日志和模型调用审计通过 `traceID` 关联。访问日志表示 HTTP 响应准备完成。流式请求另外记录实际的 SSE 消费结果，候选端点与同端点内的 HTTP 尝试分别计数。
_Avoid_: request payload dump

**Pond Pool（协程池）**:
基于 `github.com/alitto/pond` 的协程池，管理异步任务提交。提供 `SubmitModelCallAuditTask`（审计写入）、`SubmitMessageStoreTask`（消息持久化）等池方法。池大小、队列容量可配置，优雅关闭时 draining 等待进行中任务。
_Avoid_: goroutine pool, task queue, worker pool

**SessionDetailCache（会话详情缓存）**:
三层 Redis 读缓存（SessionMeta + Message + Tool）以加速 session 详情加载。缓存 TTL 统一 1h，不做主动失效。cache miss 降级到 DB，不阻断请求。适用于 session 详情 metadata 接口和 message/tool 分页列表接口。
_Avoid_: detail cache, session cache, performance cache

**Graceful Shutdown（优雅关闭）**:
接收 SIGINT/SIGTERM 后按顺序执行 8 步关闭：停止 cron → 停止协程池 → draining 拒绝新请求 → 等待在途请求完成 → 关闭 HTTP Server → 同步日志 → 关闭 DB → 关闭 Redis。K8s 部署配合 `terminationGracePeriodSeconds: 660` + `preStop: sleep 10` 实现无损下线。
_Avoid_: shutdown sequence, graceful stop, pod termination

**RequestTPS（请求 Token 吞吐）**:
`/metrics/runtime` 的 token 速率指标（2026-11-03 起 Monitor 页不再展示，接口仍输出），衡量单位时间内大模型调用的 token 吞吐，输入（input）与输出（output）两条曲线。数据源为每次模型调用收尾（`recordModelCall` seam）的 usage 统计，经 Prometheus counter（`llm_token_usage_total{direction}`）→ Flusher 快照 → 聚合层按桶求正向 delta ÷ 桶宽得 tokens/sec，跨 pod 求和。统计范围覆盖所有模型调用（流式与非流式），与审计 `ModelCallAuditTask`、Token Rate Limiter 口径一致。
_Avoid_: token rate, tps

**StatusCodeCounts（状态码数量）**:
`/metrics/runtime` 的状态码序列（2026-11-03 起 Monitor 页只保留 QPS / CPU / 内存 / 协程 / 网络收发，本序列不再展示，接口仍输出），按时间桶展示各 HTTP 状态码的请求数量（折线，每状态码一条线）。数据源为 `HTTPCollector` 中间件在 `c.Next()` 后按响应状态码计数的 counter（`http_requests_total{status_code}`），与 QPS 图同口径（跳过 health/metrics 探活路径）；聚合层按桶对相邻快照各状态码求正向 delta 后跨 pod 求和，输出窗口内出现过的状态码固定成列，无请求的桶补 0。注意：业务错误按项目约定以 HTTP 200 + `{"error":{...}}` 下发，因此本面板不等于「业务错误数量」；429（限流）、413（BodyLimit）、404/405（路由）、502（上游连接失败）与上游透传状态码会如实体现。审计侧的请求成功率（`dashboard.request_rate`）是另一条口径（审计表 `UpstreamStatusCode`），与本面板无关。
_Avoid_: success rate, error rate

**NetworkIO（网络收发）**:
monitor 面板的网络下行（接收，`netRx`）/ 上行（发送，`netTx`）速率，单位 bytes/s，跨 pod 求和。数据源为 Prometheus `ProcessCollector` 的 `process_network_{receive,transmit}_bytes_total`（Linux 读 `/proc/<pid>/net/netstat` 的 IpExt In/OutOctets，即 pod 网络命名空间的 IP 层总流量，含客户端、上游 LLM、Redis、PG 等全部连接；macOS 不提供，本地恒为 0），经 Flusher 快照 → 聚合层按桶求正向 delta ÷ 桶宽。
_Avoid_: bandwidth, throughput

## Agent Runtime（Agent 运行时）

**AgentRuntime（Agent 运行时）**:
独立微服务，负责 Agent 的执行引擎。基于 eino v0.9 的 ChatModelAgent + TurnLoop 实现 ReAct 循环（LLM 推理 → 工具调用 → 执行结果 → 循环），通过 Docker 沙箱容器执行命令与文件操作。与 aris-mass 通过 gRPC stream 通信（aris-mass 下发控制指令 + 接收事件流），以 API Key 客户端方式通过 aris-mass 调用 LLM。共享 aris-mass 的 Postgres 实例，维护独立的 AgentSession 表。
_Avoid_: agent engine, agent executor, agent worker

**AgentSession（Agent 对话会话）**:
一次 Agent 对话窗口的生命周期聚合。与 aris-mass 的 model-layer Session（一次 LLM API 调用）是包含关系：一个 AgentSession 包含多次 LLM 调用（对应多个 model-layer Session）。AgentSession 记录用户意图、LLM 调用序列、沙箱命令执行记录、文件变更、执行结果。由 agent-runtime 独立管理，存储在其 AgentSession 表中。
_Avoid_: agent conversation, agent chat, agent thread

**Channel（通道）**:
用户与 Agent 交互的通信界面。第一期唯一 channel 为 Web 对话窗口。统一接入 aris-mass 控制平面，由 aris-mass 负责认证、会话路由和事件转发，agent-runtime 不直接暴露给外部。后续可扩展为更多 channel（企微、飞书等）。
_Avoid_: platform, interface, adapter

**Sandbox（沙箱）**:
Agent 的命令与文件执行环境。第一期使用 Docker 容器（Alpine 镜像，内存限制 256m），通过 bind mount 持久化 workspace（`/data/agent-workspace/{user_id}:/workspace`）。提供六大工具：bash（执行任意 shell）、read（读取文件）、write（写入文件）、edit（精确替换文件片段）、ls（列出目录）、grep（文件搜索）。沙箱操作通过 Sandbox 接口抽象，底层可切换为 CubeSandbox 等替代实现。
_Avoid_: container, execution environment, sandbox environment

**TurnLoop（多轮循环）**:
eino v0.9 提供的持续运行、外部驱动的多轮 Agent 运行时。通过 Push 接收外部消息，GenInput 组装输入，PrepareAgent 构建 Agent，OnAgentEvents 消费事件流。支持 Preempt（打断当前 turn）、Checkpoint/Resume（状态持久化与断点恢复）、Graceful Stop。agent-runtime 中每个 AgentSession 对应一个 TurnLoop 实例。
_Avoid_: conversation loop, agent loop, event loop

**ChatModelAgent（对话模型 Agent）**:
eino ADK 的 Agent 实现，封装 ChatModel + Tools + ReAct 循环。通过 aris-mass 调用 LLM（以 API Key 客户端方式，复用 aris-mass 的 EndpointResolver、跨协议转换、限流与审计），工具调用在沙箱中执行。agent-runtime 中每个 Agent 定义对应一个 ChatModelAgent 实例。
_Avoid_: ai agent, llm agent, model agent

**SessionState（会话状态）**:
AgentSession 的运行状态机，由 aris-mass 维护（消费 gRPC event stream 时更新）：`idle`（等待用户消息）、`running`（Agent 执行中）、`interrupted`（被中断/出错）。用户断线重连时 aris-mass 根据该状态决定续订事件流（ResumeStream）还是等待新消息。
_Avoid_: session status, run state, execution state

**CheckpointStore（检查点存储）**:
eino TurnLoop 的状态持久化存储，基于 Redis。在每次 turn 完成后保存 checkpoint。agent-runtime 进程崩溃后可从 checkpoint 恢复，重放未完成的 turn。为 agent-runtime 专属的 Redis namespace，与 aris-mass 共享 Redis 实例。
_Avoid_: state store, snapshot store, resume store

**AgentEvent（Agent 事件）**:
agent-runtime 通过 gRPC stream 返回给 aris-mass 的实时事件。包含：assistant 文本消息（流式分块）、reasoning/thinking 内容、工具调用开始、工具调用结果、interrupt（如询问用户）、turn 完成通知、错误、状态变更。aris-mass 接收到后通过 WebSocket 推送到 Web 前端 channel。
_Avoid_: agent message, execution event, agent update

## Agent Connections（Agent 连接）

**本机 Agent（Local Agent）**
`aris agent start` 在连接前告知服务器地址、账号可见范围、本机工具权限及后台持续运行的影响。仅完成注册并保存状态后确认连接，重复启动显示已有实例。`aris agent status` 以守护锁和启动批次判断已停止、注册中或运行中；连接、清单同步、工具扫描与最近任务异常是相互独立的状态。正在重连不等于进程已停止，最近清单同步时间不代表所有工具都已恢复。`aris agent stop` 只请求停止原批次，未运行时也成功，等待超时不报成功。它不同于普通 `aris status` 的客户端检查和服务端 Agent Runtime。

**本机 Agent 开机自启与自愈（Local Agent Autostart）**
`aris agent start` 会写入私有、带版本的 `~/.aris/agent/autostart` 授权标记，绑定规范化服务地址、配置来源、凭据身份及授权世代，不保存明文密钥。已有绑定配置的 v1 标记在持锁核实后迁移。改用另一份配置或更换凭据须重新授权。普通自启拒绝旧空标记；不能证明原进程同身份交接时，须显式执行 `aris agent start`。该命令会幂等安装用户级服务（macOS `~/Library/LaunchAgents/top.lvlvko.aris.agent.plist`、Linux `~/.config/systemd/user/aris-agent.service`），并尽力立即激活；激活不可用时降级为原后台模式并告警。服务以 `ARIS_AGENT_FOREGROUND=1 aris agent start` 前台运行守护进程，服务单元携带经过过滤的绝对 PATH 目录，不含密钥。意外退出、注册网络失败与崩溃由 OS 监督者按节流重启；显式停止、认证失败、配置变更、设备或配置异常以退出码 0 结束，不触发重启循环。`aris agent stop` 删除 `autostart` 标记并写停止标志，跨重启保持停止直到再次 `start`。Linux 未登录时自启需用户自行执行 `loginctl enable-linger "$USER"`。

**本机 Agent 换版与重启（Local Agent Restart）**

运行中的 Agent 检测 `aris update` 对原安装路径的原子替换；`aris agent restart` 可手动请求同样的切换，未运行时按 `start` 授权启动。重启请求按 BootID 合并：已发出的领取按原 PollID 和 `receiptOnly` 取回执，回执过期也不重派，新一轮只续租不接单，等任务终态回执落地后下线，再用安装位置的二进制注册新批次。PID 可复用，不能作为换版成功的依据。`stop` 撤销授权并取消排队重启。旧版（如 v0.3.3）不支持主动排空，首次升级需手动重启，迁移期间应暂停派发新任务。

**本机事件日志（Agent Log）**
仅持锁守护进程向 `~/.aris/agent/agent.log` 追加 UTC JSONL 事件。除事件码、级别、白名单原因、工具及计数外，启动记录进程 PID，任务记录操作类型；注册结果、进程停止及已执行任务的终态记录耗时（`durationNs`）。仅控制面请求导致的注册失败、断连、同步失败、进程异常停止或任务回执失败可附 `traceID`，取自该响应单一、规范的小写 UUID v4 `X-Trace-Id`。启动失败沿用查日志提示；纯本地错误、原生工具失败和没有响应头时不附编号。新版本可回读旧行，降级到旧版时严格解码可能跳过含新字段的行。不保存凭据、任务或会话 ID、路径、对话及原始错误。5 MiB 轮转，保留一份 `.1`；本次运行曾丢失日志会在状态中提示，不阻止任务。`aris agent logs` 停机、未配置或离线也可查看；跨两份文件按写入顺序先以 `--level info|warn|error` 过滤，再取 `--tail N` / `-n N`（默认 50，0 到 10000）。`--follow` / `-f` 继续跟随，`-n 0 -f` 只看新增，Ctrl+C 只结束查看。`--json` 按白名单重新编码，每行一个事件，无记录则为空，诊断写 stderr。

**CLI 展示语言（CLI Locale）**
每个 `aris` 进程启动时依次采用 `ARIS_LANG=zh|en`、macOS 系统首选语言、`LC_ALL` / `LC_MESSAGES` / `LANG` 中首个非空值；中文标签显示简体中文，其余回退英文。`aris agent logs` 默认以 Zap 控制台格式回放本地时间、级别、原始事件码和结构化字段，日志行不翻译、不按终端宽度折行。管道和 `NO_COLOR` 不着色。裸版本、`status --json`、日志事件码、配置、模型导出和线上协议不随展示语言改变。

**原生会话（Native Session）**
Codex 或 Pi 在本机保存的对话。用户通过 `aris agent start` 启动守护进程，按账号、安装实例、工具、工作目录和会话共同定位目标。原生会话标识仅在该范围内有效。删除将对话移入本机归档。

**网关会话（Session）**
代理捕获的请求与响应记录，沿用评分、分享、审计和训练数据的访问规则。网关会话 ID 和根据 User-Agent 推断的 AgentHarness 均不能授权操作原生会话。

**已登记设备（Registered Machine）**
每个账号最多保留 64 台设备；已登记设备可续期或重新启动，最后心跳 7 天后释放名额。同一批次内，完整清单的内容、能力和写入版本均不变时沿用原可见版本。吊销设备绑定的 API Key 也会阻止已在等待的轮询领取任务。

**连接任务（Agent Task）**
对本机发起的一次读取历史、新建、发送、改名或归档操作。API 按账号和 `taskId` 在有效期内幂等受理。浏览器离开只断开读取，守护进程仍可执行。任务中断时先核对本机结果，不自动重新执行。

**原生模型清单与会话偏好（Model Selection）**
协议 v2 的 `modelSelection` 表示工具支持枚举，`models` 是本机上报的可选模型，不是网关模型别名。按不透明的 `modelKey` 区分同名模型，`effort` 只能选该模型支持的推理强度。显式 `followNative` 表示跟随本机，与模型及强度互斥。选模任务执行前在目标进程复核，撤档不改派、不启动推理。成功后按完整原生会话目标记录用户选择；原生已受理后报告的 `routedModel` 只是本轮实际模型，不改变下轮偏好。成功选择模型但未指定强度时，服务端在会话上标记 `nativeEffort=true`（仅强度由本机决定）；不能由 CLI 上报或从缺档的历史推断。旧格式续聊继承已确认的选择，排队期间改变则拒绝，交付值不改变原请求幂等摘要或偏好。

**可见消息块（Message Part）**
原生历史和在线事件按首次出现顺序展示正文、公开思考或摘要、工具调用。流内按任务、`messageId` 和块 ID 归并，`append` 追加，`put` 替换完整快照。并行工具按本轮 `callId` 对应输入和结果，不按名称或完成顺序匹配。原始推理、签名和工具内部对象不属于可见内容。

**已应用序号（lastAppliedSeq）**
网页已按顺序合入当前任务内容的最后一条事件序号。API 的 `lastSeq` 表示已保存进度，`ackSeq` 供守护进程核对连续写入。网页只在对应内容仍在内存时使用非零 `after`。

**在线读取边界**
显式下线或满 60 秒没有心跳即离线。机器列表仍提供身份和最后在线时间，不返回工具目录和活动任务；清单、任务、回放和历史都不再允许新增读取，包括已打开的流。清单续期 7 天和任务回放保留期都不是离线读取授权。当前启动批次发布完整目录前，不能复用上一批次的目录。读页与派单均核对清单归属；旧副本遗留的过期清单必须完成有效重报。
