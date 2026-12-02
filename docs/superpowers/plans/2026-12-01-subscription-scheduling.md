# 订阅账号调度二期 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 订阅账号在同一会话内稳定复用缓存，并按实时额度、429 与在途数调度；P0（A1–A3）+ P1 调度（A4–A6）。

**Architecture:** 调度信号（亲和、额度、沉底、在途）全部收口到领域服务 `EndpointResolver`：它读取信号排序候选，也接收调用方回写的反馈（`NoteRateLimited` / `NoteQuota`）。usecase 构造函数不变；每次尝试的收尾工作通过 ctx 里的「尝试票据」在 `recordModelCall` 统一完成（亲和提交、额度回写）。transport 只负责订阅端点的并发信号量、在途计数与 429 不重试。

**Tech Stack:** Go 1.25、fx、go-redis（miniredis 测试）、GORM/PostgreSQL、sonic。

**Spec:** `docs/superpowers/specs/2026-12-01-subscription-scheduling-design.md`

## Global Constraints

- 额度阈值：偏低 `>=90`，用尽 `>=98`；亲和价值门槛 `1024` token；冷却 5 分钟 / 1 小时；sink TTL 30 分钟；额度写库节流 30 秒、写超时 5 秒。
- 配置：`upstream.oauth.max_concurrent` 默认 2；`upstream.oauth.queue_timeout` 默认 30s；`upstream.bulkhead.enabled=false` 时两类信号量都关闭。
- Redis key：`affinity:v2:{userID}:{alias}:{key}` → `{endpointID}|{worth}`；`upstream:sunk:{endpointID}` → Unix 毫秒。
- Session metadata 保留键：`aris_client_session_id` / `aris_agent_id` / `aris_parent_agent_id`。
- 额度、sink、亲和读写全部 fail-open；api_key 候选的分档与权重顺序不变，sink 与额度排序只作用于订阅候选。
- 项目硬约束：sonic、ierr、测试只放 `test/unit/<topic>`、无 testify、字面量走常量、domain 不得 import dto/util/infra、application 不得 import infrastructure/cache。

## Review Focus

1. 混合档（api_key 与订阅同 priority）：api_key 的相对位置必须不变 → `endpoint_scheduling` 用例 `TestOrderSubscriptionsKeepsAPIKeySlots`。
2. 额度快照全空 / 未探测（存量订阅端点首次上线）：排在健康账号前面而不是被当成用尽 → `TestOrderSubscriptionsUnknownFirst`。
3. 响应头只给一半字段或非数字：不得写入 0% 覆盖探测值 → `TestParseQuotaHeadersRequiresPairs`。
4. 亲和指向已用尽 / 已沉底账号时，即使轮内也不置顶 → `TestAffinityYieldsSpentAndSunk`。
5. Redis 不可用：亲和、sink 读写失败不得影响请求 → 亲和 / sink 缓存用例覆盖读失败返回未命中。

---

### Task 1: 值对象、枚举与常量

**Files:** Modify `internal/domain/llmproxy/vo/quota_snapshot.go`、`internal/common/enum/`（新 `affinity.go`）、`internal/common/constant/{http,string,upstream,ctx}.go`、`internal/config/config.go`；Test `test/unit/oauth_quota_headers/merge_test.go`、`test/unit/endpoint_scheduling/reading_test.go`

**Produces:**
- `func (s QuotaSnapshot) MergeWindows(ws []QuotaWindow, at time.Time) QuotaSnapshot`（同 key 替换、其余保留、PlanType 保留、新 key 追加）
- `type QuotaReading struct { Known bool; Used float64; Renewals []time.Time }`；`func (s QuotaSnapshot) ReadingFor(upstreamModel string, now time.Time) QuotaReading`
- `enum.AffinityOutcome`：`stick` / `cold` / `yield_spent` / `yield_sunk` / `miss` / `none`
- `config.UpstreamOAuthMaxConcurrent int`、`config.UpstreamOAuthQueueTimeout time.Duration`

- [ ] 写测试：MergeWindows 保留 `seven_day_sonnet` 与 plan_type；ReadingFor 中带模型后缀的窗口只对含后缀的模型计入、已过重置时间的窗口归零并顺延、Renewals 按窗口时长降序。
- [ ] 实现并跑 `go test ./test/unit/oauth_quota_headers/ ./test/unit/endpoint_scheduling/`。

### Task 2: Resolver 调度

**Files:** Modify `internal/domain/llmproxy/service/resolver.go`、Create `internal/domain/llmproxy/service/scheduling.go`、Modify `internal/domain/llmproxy/aggregate/endpoint.go`、`internal/infrastructure/repository/endpoint_repository.go`；Test `test/unit/endpoint_scheduling/order_test.go`、`test/unit/endpoint_resolver/affinity_test.go`（改写）

**Produces:**
- `type AffinityRecord struct { EndpointID uint; Worth int }`；`EndpointAffinity.Get(ctx, userID, alias, key) (AffinityRecord, bool)`、`Put(ctx, userID, alias, key string, rec AffinityRecord, ttl time.Duration)`
- `type AffinityHint struct { Key string; WithinTurn bool }`
- `EndpointSink { Mark(ctx, endpointID uint); SunkAt(ctx, ids []uint) map[uint]time.Time }`、`EndpointLoad { InFlight(endpointID uint) int; Full(endpointID uint) bool }`、`QuotaRecorder { Record(ctx, endpointID uint, windows []vo.QuotaWindow) }`、`SchedulingSignals { Sink; Load; Quota }`
- `Candidate.Sched CandidateSched{Quota vo.QuotaReading; SunkAt time.Time; InFlight int; Full bool}`
- `func OrderSubscriptions(cands []Candidate)`（纯函数，规则见 spec §4.4）
- `EndpointResolver.ResolveCandidatesWithAffinity(ctx, userID, alias, hint AffinityHint, matcher) ([]Candidate, enum.AffinityOutcome, error)`、`NoteRateLimited(ctx, endpointID uint)`、`NoteQuota(ctx, endpointID uint, windows []vo.QuotaWindow)`
- `NewEndpointResolver(endpointRepo, modelRepo, sharedPoolFallback bool, affinity EndpointAffinity, signals SchedulingSignals)`
- `Endpoint.SetOAuthQuota(vo.QuotaSnapshot)` / `OAuthQuota()`；`fillOAuthStatus` 同时读取额度列

- [ ] 写排序测试（Review Focus 1、2 及 spec §7 列表）与亲和测试（stick 轮内 / stick 跨轮 worth≥1024 / cold / yield_spent / yield_sunk / miss / none）。
- [ ] 实现；机械更新 `NewEndpointResolver` 的全部测试调用点（追加 `service.SchedulingSignals{}`）与两个 fake resolver。
- [ ] 跑 `go test ./test/unit/endpoint_scheduling/ ./test/unit/endpoint_resolver/`。

### Task 3: 基础设施信号

**Files:** Modify `internal/infrastructure/cache/endpoint_affinity.go`、Create `internal/infrastructure/cache/endpoint_sink.go`、Modify `internal/infrastructure/repository/oauth_credential_repository.go`、`internal/domain/llmproxy/repository.go`、`internal/infrastructure/transport/{guard,retry,anthropic,openai}.go`、`internal/domain/llmproxy/vo/upstream_endpoint.go`；Test `test/unit/affinity/affinity_test.go`、`test/unit/transport/subscription_guard_test.go`、`test/unit/transport/retry_test.go`

**Produces:**
- `cache.NewEndpointSinkCache(rdb) service.EndpointSink`
- `OAuthCredentialRepository.MergeQuotaWindows(ctx, endpointID uint, windows []vo.QuotaWindow, at time.Time) error`（事务内 `FOR UPDATE` 读快照、合并、只写快照两列）
- `vo.UpstreamEndpoint.EndpointID uint`
- `EndpointGuard.Allow(ctx, ep vo.UpstreamEndpoint) (*GuardLease, error)`；订阅端点走独立信号量；实现 `service.EndpointLoad`
- `transport.SendUpstreamWithRetryIf(ctx, module string, retryable func(error) bool, sendFn, fields...)`；订阅端点 429 不重试

- [ ] 写测试：亲和 v2 值往返与自定义 TTL；sink Mark/SunkAt 与 Redis 关闭时返回空；订阅信号量满后排队、超时返回 `BulkheadFullError`、在途计数随租约释放归零、api_key 不计数；订阅 429 只发一次。
- [ ] 实现并跑对应包测试。

### Task 4: 应用层

**Files:** Modify `internal/application/llmproxy/usecase/{affinity,common,recorder,anthropic,openai,openai_store,anthropic_store,openai_decision,trigger_capture}.go`；Create `internal/application/llmproxy/oauthquota/{headers,recorder}.go`；Test `test/unit/affinity/session_test.go`、`test/unit/oauth_quota_headers/headers_test.go`、`test/unit/oauth_quota_headers/recorder_test.go`、`test/unit/llmproxy_usecase/scheduling_feedback_test.go`

**Produces:**
- `usecase.ClientSessionOf(ctx) ClientSession{SessionID, AgentID, ParentAgentID string}`；`AffinityKey` 签名不变
- `usecase.IsToolTurnChat / IsToolTurnAnthropic / IsToolTurnResponse`
- `usecase.AffinityStay(task *dto.ModelCallAuditTask, ep *aggregate.Endpoint) (worth int, ttl time.Duration)`
- `oauthquota.ParseQuotaHeaders(authType enum.EndpointAuthType, h http.Header, now time.Time) []vo.QuotaWindow`
- `oauthquota.NewRecorder(store WindowMerger) *Recorder`，实现 `service.QuotaRecorder`

- [ ] 写测试：9 个会话头优先级、Grok 摘要例外、128 截断、子代理键；三协议轮内判定；worth/TTL 表；头解析（量纲、半对、非有限数、rejected、图片额度、reset-after-seconds）；Recorder 节流与分级变化立即写；usecase 层 429 调用 NoteRateLimited（订阅）/不调用（api_key）、成功收尾提交亲和、失败不提交、fallback 后亲和改写为新端点、元数据写入三个 aris_* 键。
- [ ] 实现：`runWithFallback(ctx, module string, rc routeContext, cands, attempt)` 统一注入尝试票据与 429 回写；`recordModelCall` 收尾回写额度、成功提交亲和。
- [ ] 跑 `go test ./test/unit/...`。

### Task 5: 装配、文档与 E2E

**Files:** Modify `internal/bootstrap/modules/repository.go`、`CONTEXT.md`；Create `test/e2e/subscription_scheduling/subscription_scheduling_test.go`

- [ ] fx 装配：sink 缓存、Recorder、Resolver 的 `SchedulingSignals`（Load 取 `*transport.EndpointGuard`）；`test/unit/bootstrap` 的 `fx.ValidateApp` 通过。
- [ ] CONTEXT.md 更新 EndpointAffinity，新增 SessionHeader、QuotaObservation、EndpointSink、SubscriptionScheduling 词条。
- [ ] E2E：`ARIS_E2E_OAUTH_MODEL` 未设置时 `t.Skip`。
- [ ] 全量：`make lint`、`make test`。
