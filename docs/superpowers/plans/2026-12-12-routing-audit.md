# 请求路由与重试详情实施计划

> **执行方式**　使用 `executing-plans` 逐项执行并用复选框记录进展。此稿只做规划。提交、推送和部署另按项目授权执行。

**目标**　一条模型调用审计解释重试、切换、最终结果和耗时，成功率与费用统计不变。

**架构**　同端点重试由传输层观察，切换由用例层记录，共享本次调用的有界历史。终局生成只读快照，随现有异步审计写入。管理端复用审计列表和详情弹窗。

**技术栈**　Go 1.25.1、Fiber/Huma、GORM、PostgreSQL、Next.js、Vitest。

**设计依据**　[请求路由、缓存费用与上游压缩](../specs/2026-12-12-gateway-audit-cache-compression-design.md)

## 全局约束

- 在实施分支开始前按 `docs/agents/workflow.md` 加载 Go 后端清单，先运行 `use-modern-go list`。涉及 DTO 或路由执行 Huma 规范。遵循项目测试目录、日志白名单和权限约定。
- 以下路径均相对仓库根。每项先补指定测试并确认覆盖缺口，再实现，复跑同一命令至通过。已有实现先跑回归，测试已绿时保留行为。
- 保留原有调度和失败策略。每次调用只入账一次，历史最多 16 个动作。普通用户不能通过历史看到其他人的端点名。

## 审查重点

1. 退避中取消不能产生未发生的重试，见任务 1。
2. OAuth 429 直接跨端点，404 证据写入与成功清除都需保留，见任务 1。
3. SSE 交付后失败不得重放，见任务 2。
4. 第 17 个动作只增加省略数，后续修改不能污染已提交的快照，见任务 2。
5. Demo、跨租户查询及旧数据必须遵循脱敏与空值语义，见任务 3。

---

## 任务 1 · 捕获真实发生的动作

**已有入口**　`internal/application/llmproxy/usecase/common.go` 的 `runWithFallback` 和 `internal/infrastructure/transport/retry.go` 的 `SendUpstreamWithRetryIf`。核对 `feature/responses-pricing-audit-2026-12-11` 的未提交实现，保留主线 `attemptTicket`、`markModelHealth`、`clearModelHealth` 与亲和判断。

- [x] 在 `test/unit/transport/retry_test.go` 加 `TestRetryObserverCancellation`，用受控取消验证没有虚构动作。在 `test/unit/llmproxy_usecase/fallback_audit_test.go` 扩展 `TestFallbackAuditsOnlyFinalOutcome`，覆盖同端点重试后切换、订阅 429、模型不存在、全部失败。
- [x] 运行 `rtk go test -count=1 ./test/unit/transport ./test/unit/llmproxy_usecase ./test/unit/endpoint_resolver`，核对动作顺序与原有尝试次数。
- [x] 复用或新增 `internal/common/enum/routing.go`、`internal/common/model/routing.go`、`internal/application/llmproxy/usecase/routing_audit.go`。在 `internal/common/constant/ctx.go` 和 `internal/common/constant/resilience.go` 声明观察入口和事件上限。沿用 `RoutingHistory.Add`、`Snapshot` 和 `newRoutingEvent`，每次调用创建独立实例。
- [x] 进入下一次尝试时确认动作发生。重试保存单次请求耗时和退避毫秒数，切换保存端点累计毫秒数与目标。在写入前按端点 ID 生成请求内的稳定序号，持久化事件只含 `endpoint`、`nextEndpoint`、`endpointSeq`、`nextEndpointSeq`、`action`、`reason`、`statusCode`、`durationMs`、`backoffMs`。没有 HTTP 响应时省略状态码。亲和结果单独放在调用级，按已有枚举输出。
- [x] 复跑上述测试和 `rtk go test -count=1 ./test/e2e/model_health_probe`，确认 404 探测与回退规则无变化。

## 任务 2 · 让终局审计携带历史

**写入路径**　`internal/application/llmproxy/usecase/recorder.go` → `internal/dto/asynctask.go` → `internal/infrastructure/pool/store_pool.go` → `internal/domain/modelcall/aggregate/audit.go`、`internal/domain/modelcall/aggregate/reconstruct.go` → `internal/infrastructure/repository/audit_repository.go` 与 `internal/infrastructure/database/model/model_call_audit.go`。

- [x] 新增 `test/unit/model_call_audit/routing_test.go` 的 `TestRoutingHistorySnapshot`，依次写入 17 个事件，断言前 16 个顺序不变、省略 1 个、快照互不影响。扩展 `test/e2e/chat_to_response/responses_audit_test.go`，覆盖切换成功、流内失败和客户端取消。
- [x] 运行 `rtk go test -count=1 ./test/unit/model_call_audit ./test/e2e/chat_to_response`，核对缺失的历史和终局审计行数。
- [x] 沿用草稿可空 JSON 列，每条审计有且仅有一个 `routing` 对象，含 `events` 和 `omitted`，无历史时允许为空。按现有 GORM 迁移机制扩列，补 `internal/common/constant/sql.go` 的显式投影。异步提交之前复制历史，SSE 完成后才确定终局。中间失败继续使用原来的延迟审计机制。
- [x] 复跑测试。对比同一 Trace ID 下的调用次数、成功数、Token 和金额，确认没有多计，老数据可读。确认首个 502 和后续成功仅产生一行审计。

## 任务 3 · 详情展示与访问边界

**读端**　`internal/application/audit/query/list_audit_logs.go`、`internal/application/audit/query/service.go`、`internal/application/audit/port/handler.go`、`internal/handler/audit.go`、`internal/dto/audit.go`。扩展现有 `GET /api/web/v1/audit/model/log/list`，保留分页、筛选和 JWT 权限。

- [x] 在 `test/e2e/demo/demo_account_test.go` 和 `test/e2e/chat_to_response/responses_audit_test.go` 测试管理员、本人、其他用户和 Demo 响应。加入两个同名候选端点，确保内部身份可区分且序号在同一次请求内稳定。
- [x] 在 `web/src/app/(dashboard)/audit/model/audit-details.test.tsx` 测试重试、切换、终局、截断提示、无明细和长名称。运行 `rtk npm --prefix web run test -- audit-details`。
- [x] 服务端先按权限裁剪，内部 ID 不下发。普通用户的中间端点只用已保存的序号，旧记录没有序号时统一匿名，Demo 省略整个历史。以 `web/src/app/(dashboard)/audit/model/audit-details.tsx` 复用或补齐弹窗，接入同目录 `page.tsx` 和 `web/src/lib/types.ts`，同步 `web/src/locales/` 下中、英、日文案。保留后续缓存明细区。
- [x] 复跑前端用例及 `rtk go test -count=1 ./test/e2e/demo ./test/e2e/chat_to_response`。检查 360 px 和桌面视口，事件时长不相加，用户关闭弹窗后焦点回到入口。同步 `CONTEXT.md` 与 `web/CONTEXT.md`。
- [x] 运行 `rtk make test`、`rtk make lint`、`rtk make web-lint`。若列表体积或渲染开销显著增加，先停用历史返回，保留可空字段和既有终局审计。

---

## 实施记录（2026-12-12）

- 已在 `feature/gateway-audit-cache-compression-2026-12-12` 分支按上述契约落地；`go build ./...`、`go test ./cmd/... ./internal/... ./test/...`、`npm run lint/format:check/typecheck/test` 全部通过。
- 未在本机执行的生产/环境相关验证：360px 视口人工检查、Demo 真机账号链路（`test/e2e/demo` 需要 BASE_URL/ADMIN_TOKEN/USER_TOKEN，缺少时按设计跳过）、压缩功能对真实上游的字节与时延对照（计划禁止探测生产）。
- 同名端点受 `endpoints(user_id,name,deleted_at)` 唯一约束限制无法在同一用户下创建，路由审计改用「不同名候选 + 请求内稳定序号」验证身份区分；端点分组按名称快照，同名合并。
