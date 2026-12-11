# Messages→Responses、自动缓存与端点健康探测实施计划

> **For agentic workers:** 按任务顺序执行；每个任务先写失败测试，再写最小实现，再跑测试。

**目标：** 补齐 Anthropic 入口→Responses 翻译、翻译路径自动缓存注入、404 证据与主动探测。

**架构：** 复用现有 converter 组合；缓存注入在 Anthropic 请求 DTO 上设置顶层 `cache_control`；健康证据存 Redis，由 resolver 排序和 Cron 复验。

**技术栈：** Go 1.25、Fiber/Huma、sonic、Redis、miniredis、robfig/cron。

**Spec:** `docs/superpowers/specs/2026-12-11-anthropic-responses-cache-health-design.md`

## 全局约束

- Go 代码遵循 `use-modern-go` 输出、项目 lint（禁 errors.New/fmt.Errorf、禁本地 const、测试放 `test/unit|e2e`）。
- 不新增数据库迁移；健康证据仅存 Redis。
- 不改变原生 Anthropic 请求行为；自动缓存只作用于 Chat/Responses→Anthropic 翻译路径。

## 任务

### Task 1: 自动缓存注入

**Files:**
- Modify: `internal/common/enum/anthropic.go`
- Create: `internal/application/llmproxy/converter/auto_cache.go`
- Modify: `internal/application/llmproxy/usecase/openai_chat.go`
- Modify: `internal/application/llmproxy/usecase/openai_response.go`
- Modify: `internal/config/config.go`
- Modify: `env/api.env.template`
- Test: `test/unit/converter/auto_cache_test.go`

**Interfaces:**
- Produces: `converter.ApplyAutoCacheControl(req *dto.AnthropicCreateMessageReq) bool`
- Produces: `config.GatewayAutoCacheControl bool`

- [ ] 写失败测试：已带 cache_control 不覆盖；短前缀不加；长前缀加顶层 ephemeral。
- [ ] 运行测试确认失败。
- [ ] 实现枚举、helper、开关与两处调用。
- [ ] 运行测试通过。

### Task 2: Messages→Responses

**Files:**
- Modify: `internal/application/llmproxy/usecase/compat_route.go`
- Modify: `internal/application/llmproxy/usecase/anthropic.go`
- Modify: `internal/application/llmproxy/usecase/trigger_capture.go`
- Create: `internal/application/llmproxy/usecase/anthropic_response.go`
- Test: `test/unit/converter/anthropic_to_response_test.go`

**Interfaces:**
- Produces: `anthropicUseCase.forwardMessageViaResponse(ctx, req, m, ep) (port.Result, error)`
- Consumes: `ResponseProtocolConverter.ToResponseRequest`、`ResponseToChatStreamConverter`、`OpenAIProtocolConverter.ToAnthropicSSEResponse`

- [ ] 写失败测试：Anthropic 请求组合转换为 Responses（instructions/input/tools/store=false/stream=true）。
- [ ] 写失败测试：Responses SSE → Chat chunk → Anthropic SSE 事件序列。
- [ ] 运行测试确认失败。
- [ ] 实现路由、usecase 流式/非流式消费者与审计映射。
- [ ] 运行测试通过。

### Task 3: 404 证据与主动探测

**Files:**
- Create: `internal/domain/llmproxy/service/model_health.go`
- Create: `internal/infrastructure/cache/model_health.go`
- Modify: `internal/domain/llmproxy/service/resolver.go`
- Modify: `internal/application/llmproxy/usecase/common.go`
- Modify: `internal/bootstrap/modules/repository.go`
- Create: `internal/cron/model_health_probe.go`
- Modify: `internal/cron/cron.go`
- Modify: `internal/common/constant/cron.go`
- Modify: `internal/config/config.go`
- Tests: `test/unit/cache/model_health_test.go`、`test/unit/endpoint_resolver/model_health_test.go`、`test/unit/cron/model_health_probe_test.go`

**Interfaces:**
- Produces: `service.ModelHealth`（Unavailable/Mark/Clear/List）
- Produces: `service.SchedulingSignals.Health`、`usecase.SchedulingFeedback.Health`

- [ ] 写失败测试：Redis 证据写读清、TTL；resolver 把证据候选排后、全部有证据保持原序。
- [ ] 写失败测试：探测 2xx 清除、404 保留、其他不动。
- [ ] 运行测试确认失败。
- [ ] 实现接口、Redis 实现、runWithFallback 标记、Cron 与装配。
- [ ] 运行测试通过。

## 验证

- `go test ./test/unit/converter ./test/unit/llmproxy_usecase ./test/unit/endpoint_resolver ./test/unit/cache ./test/unit/cron`
- `make test`
- `make lint`
