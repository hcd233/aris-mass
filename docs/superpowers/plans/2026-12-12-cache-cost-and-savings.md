# 缓存费用与净节省实施计划

> **执行方式**　使用 `executing-plans` 逐项执行并用复选框记录进展。此稿只做规划。提交、推送和部署另按项目授权执行。

**目标**　先核对每条请求的输入和缓存成本，再从仪表盘判断哪些模型或端点因缓存省钱、哪些增加了费用。

**架构**　沿用现有四维 Token 与费用快照。单次调用在写入时计算可比基准，区间查询只对同批快照求和。两阶段可以分开上线。

**技术栈**　Go 1.25.1、sonic、GORM、PostgreSQL、Redis、Huma、Next.js 16、Vitest。

**设计依据**　[请求路由、缓存费用与上游压缩](../specs/2026-12-12-gateway-audit-cache-compression-design.md)

## 全局约束

- 在实施分支开始前按 `docs/agents/workflow.md` 加载 Go 后端清单，先运行 `use-modern-go list`。涉及 DTO 或路由执行 Huma 规范。遵循项目测试目录、日志白名单和权限约定。
- 以下路径均相对仓库根。每项先补指定测试并确认覆盖缺口，再实现，复跑同一命令至通过。已有实现先跑回归，测试已绿时保留行为。
- 费用计算统一使用现有微单位整数及舍入函数，价格单位沿用每百万 Token。未计价与真实零值分开，价格变更不回写旧记录。
- 复用[路由详情的终局审计与权限](2026-12-12-routing-audit.md)。正常一次成功的请求即使没有重试，也能打开缓存详情。

## 审查重点

1. 缓存总写入与时长明细不能叠加计数，见任务 1。
2. 跨协议与 SSE 的最终用量必须一致，见任务 1、3。
3. 分档缺失、明确零价、改价及上下文跳档，见任务 2、3。
4. 区间净节省可负，零分母和无样本有不同含义，见任务 4。
5. 租户、Demo 脱敏、不同时间窗和维度之间不能串缓存，见任务 4、5。

---

## 单次调用

### 任务 1 · 统一原生和转换链路的 Token

- [x] 以 `test/unit/model_call_audit/token_normalization_test.go` 为入口，在 `test/unit/model_call_audit/fixtures/` 补 Responses 总量、仅明细、仅总写入、相互矛盾、读写越界、Chat 只读、Anthropic 分档与兼容供应商样例。样例保留字段存在性。
- [x] 运行 `rtk go test -count=1 ./test/unit/model_call_audit ./test/unit/openai_response_dto`。对上游总输入 10,000、读 6,000、写 1,000 的样例断言净输入 3,000。写入子项不能再次扣减。
- [x] 核对 OpenAPI 与现有草稿 `internal/dto/openai/response_rsp.go`、`internal/dto/asynctask.go` 的 `SetTokensFromResponseUsage`。使用非负上限约束，明细冲突时优先保留可信总写入，标记不可比。只收到总量时保留“时长未知”。保留 `SetTokensFromAnthropicUsage`、`SetTokensFromOpenAIUsage` 的现有输入语义。修改 `internal/dto/openai/chat.go` 前必须具备包含写入量的脱敏协议样例。
- [x] 复跑用例。将 1 小时和 12 小时写入量视为互斥协议内的子集。用量来源取真实上游终态，不能从入口协议或自动缓存开关反推。

### 任务 2 · 按当次命中规则计价

- [x] 在 `test/unit/pricing_dto/pricing_dto_test.go` 验证新字段省略、显式 0、负价拒绝、保存后再读取和清空。在 `test/unit/model_call_pricing/model_call_pricing_test.go` 补 `TestCacheCostSnapshot`，覆盖设计稿两条金额样例、时段边界、上下文跳档、分档不全、失败与未计价。
- [x] 运行 `rtk go test -count=1 ./test/unit/pricing ./test/unit/pricing_dto ./test/unit/model_call_pricing ./test/unit/model_pricing_agg`。
- [x] 在 `internal/domain/llmproxy/vo/pricing.go`、`internal/dto/pricing.go`、`internal/application/model/port/pricing.go`、`internal/infrastructure/database/model/model.go`、`internal/infrastructure/repository/model_repository.go` 同步两个可选写入价。沿用现有规则序列化与单位，沿用现有定价 DTO 的命名，新加可选 `cache_creation_30m_price` 和 `cache_creation_12h_price`，仅这两个新增字段区分省略与显式零价。原 `cache_creation_1h_price` 为零时仍回落到 5 分钟档。前端 `web/src/app/(dashboard)/upstream/pricing-editor.tsx`、`web/src/app/(dashboard)/upstream/pricing-rule.ts` 与 `web/src/lib/types.ts` 对齐。已有价卡无需重填。
- [x] 在 `internal/application/llmproxy/usecase/recorder.go` 的 `PriceModelCall` 一次匹配规则。按适用协议分档计费，短、长费用分别舍入后合并为已有写入成本。写入非零且对应价格未知时，已有通用写入价仅用于参考。缺少通用价也缺少适用分档价时，整次估算为空。未使用某档时不要求配置它的价格。禁止把草稿中的固定倍率作为所有上游通用价格。
- [x] 无缓存基准用同一条规则把全部输入按普通价计算并只舍入一次。复跑用例，断言两条样例的基准分别为 20,000 与 2,000 微美元，输入侧费用为 9,700 与 5,000 微美元。显式零价有效，缺价不可伪造零成本。

### 任务 3 · 一次写入并展示明细

- [x] 扩展 `test/e2e/chat_to_response/responses_audit_test.go` 和 `test/e2e/model_pricing/pricing_test.go`。同一用量分别走 Responses 原生、Chat 和 Messages 转 Responses，覆盖流式、非流式、失败与价格调整后再查询。先运行 `rtk go test -count=1 ./test/e2e/chat_to_response ./test/e2e/model_pricing`。
- [x] 让 `internal/dto/asynctask.go`、`internal/domain/modelcall/vo/token_breakdown.go`、`internal/domain/modelcall/aggregate/audit.go` 与 `internal/domain/modelcall/aggregate/reconstruct.go`、`internal/infrastructure/pool/store_pool.go`、`internal/infrastructure/database/model/model_call_audit.go`、`internal/infrastructure/repository/audit_repository.go`、`internal/common/constant/sql.go` 传递同一份快照。通过现有 AutoMigrate 加可空列，检查显式 Select 和重建映射。
- [x] 复用草稿的 12 小时写入量及现有四项费用。建议新增可空的无缓存输入基准 `cost_uncached_input_micro`、长档写入费用 `cost_cache_write_long_micro` 和计算状态 `cache_cost_status`。短档费用可用总写入费减长档费用。状态区分可比、仅供参考、用量不完整、未计价，旧行为空。分档未知时不输出虚拟短档。仅可比行写基准。不能把缺失价格或明细的成功记录当作免费样本。净节省在读取时用基准减三项输入费用得出，无需另存。
- [x] 在 `internal/dto/audit.go`、`internal/application/audit/query/list_audit_logs.go` 和 `internal/handler/audit.go` 暴露单次快照的可选字段。扩展 `web/src/app/(dashboard)/audit/model/audit-details.tsx` 及同目录测试，展示原始数值、计价状态与净差额。旧数据不能靠现价还原。
- [x] 复跑 E2E 和 `rtk npm --prefix web run test -- audit-details pricing-rule-defaults`。复核有缓存读但无缓存写、无路由事件的调用仍可打开。

## 区间统计

### 任务 4 · 按相同样本汇总

- [x] 在 `test/unit/dashboard_repo/breakdown_test.go` 和 `test/unit/dashboard_service/dashboard_service_test.go` 加 `TestCacheSavingsSummary`、`TestCacheSavingsScope`。设计稿两条可比记录加一条旧成功记录，期望基准 22,000、净节省 7,300 微美元、节省率约 33.18%、覆盖 2/3。另测全部缺基准、真实零、跨用户和无 Key。
- [x] 运行 `rtk go test -count=1 ./test/unit/dashboard_repo ./test/unit/dashboard_service ./test/unit/dashboard_handler`，确认旧行只影响覆盖率。
- [x] 复用 `internal/application/audit/query/dashboard_service.go` 的 `resolveScope` 和 `internal/infrastructure/repository/dashboard_repository.go` 的 `windowQuery`。新增 `QueryCacheSavings`，按业务模型 ID 或端点名快照及币种分组，按权限、窗口、维度和版本隔离读缓存。将固定 SQL 与缓存用途放在 `internal/common/constant/dashboard.go`，聚合行放在 `internal/domain/modelcall/dashboard.go`。
- [x] 新增 JWT 接口 `GET /api/web/v1/audit/stats/dashboard/cache/list`。沿用仪表盘模块权限及 `startTime`、`endTime`，新参数 `groupBy` 只接受 `model` 或 `endpoint`。在 `internal/router/audit.go`、`internal/handler/dashboard.go`、`internal/handler/audit.go`、`internal/dto/dashboard.go`、`internal/application/audit/port/dashboard.go` 和 `internal/application/audit/port/dashboard_dto.go` 对齐契约，补齐 `DashboardService`、`DashboardRepository`、`AuditHandler` 接口及测试替身。
- [x] 返回各币种的总计和分组明细。各项包含成功数、可比数、读写费用、普通净输入费用、无缓存基准、净差额和可空比率。费用使用同一批可比样本，比例由后端以 0 至 1 为 0% 至 100% 的尺度输出，净节省率允许小于 0。总计先聚合所有分组，禁止只加屏幕可见行。Demo 输出沿用名称脱敏。无 Key 不发起全量查询。
- [x] 复跑单测，新增 `test/e2e/cache_savings/cache_savings_test.go` 验证租户隔离、冷热缓存一致、区间边界和改价后历史不变。运行 `rtk go test -count=1 ./test/e2e/cache_savings`。

### 任务 5 · 仪表盘按需展开

- [x] 新增 `web/src/components/dashboard/cache-savings-panel.test.tsx`。验证正负净差额、零基准、无样本、未知价格、切换时间后过期响应不会覆盖新结果。运行 `rtk npm --prefix web run test -- cache-savings-panel`。
- [x] 在 `web/src/components/dashboard/kpi-row.tsx` 的命中率旁增加“查看缓存成本”入口。新增 `web/src/components/dashboard/cache-savings-panel.tsx`，复用同目录的面板、时间范围和请求钩子。扩展 `web/src/lib/api/dashboard.ts` 与 `web/src/lib/types.ts`，同步中英日文案。首次打开才查询，默认按模型，支持端点分组和按净节省升降序排列。
- [x] 复跑用例及 `rtk make test`、`rtk make lint`、`rtk make web-lint`。核对桌面与移动布局、键盘交互、初始仪表盘请求数量不变。同步 `CONTEXT.md`、`web/CONTEXT.md`。若快照不完整，隐藏不可信的节省数并保留已有费用展示。

---

## 实施记录（2026-12-12）

- 已在 `feature/gateway-audit-cache-compression-2026-12-12` 分支按上述契约落地；`go build ./...`、`go test ./cmd/... ./internal/... ./test/...`、`npm run lint/format:check/typecheck/test` 全部通过。
- 未在本机执行的生产/环境相关验证：360px 视口人工检查、Demo 真机账号链路（`test/e2e/demo` 需要 BASE_URL/ADMIN_TOKEN/USER_TOKEN，缺少时按设计跳过）、压缩功能对真实上游的字节与时延对照（计划禁止探测生产）。
- 同名端点受 `endpoints(user_id,name,deleted_at)` 唯一约束限制无法在同一用户下创建，路由审计改用「不同名候选 + 请求内稳定序号」验证身份区分；端点分组按名称快照，同名合并。
