# Messages→Responses、自动缓存注入与端点健康探测设计

## 意图

补齐网关三条能力，降低跨订阅使用成本并减少无效重试：

1. Anthropic Messages 入口可直接路由到仅支持 OpenAI Responses 的端点（典型场景：Claude Code 客户端使用 Codex/ChatGPT 订阅）。
2. Chat/Responses 入口翻译到 Anthropic 上游时，可自动写入提示词缓存断点，降低长上下文成本。
3. 上游返回模型不存在时留下短期证据，并在后台用最小请求主动复验，避免持续打到坏模型。

## 目标与非目标

**目标**

- 翻译矩阵新增 `Messages → Responses`，支持文本、图片、工具调用与工具结果；流式与非流式都可用。
- 自动缓存注入只作用于翻译路径（Chat/Responses → Anthropic），默认关闭、环境变量开启，客户端已带缓存标记时绝不覆盖。
- 404 模型证据写入 Redis，解析时把有证据的候选排到最后；后台 Cron 只对已有证据的 api_key 端点做最小复验。

**非目标**

- 不做 Anthropic thinking/signature 与 Responses reasoning 的等价映射：Anthropic 请求中的 thinking 块在转换时丢弃，响应不产生 thinking 事件。
- 不替订阅（OAuth）端点做主动探测，避免消耗订阅额度；其证据由后续真实请求成功时清除。
- 不做跨协议工具语义扩展（custom tool、namespace 等），仅复用现有 Chat/Responses 转换能力。
- 不改变现有熔断、额度排序与亲和逻辑。

## 设计

### 1. Messages → Responses

复用现有转换器，按“Anthropic → Chat → Responses”组合，避免新增一套映射：

- 请求：`OpenAIProtocolConverter.FromAnthropicRequest` → `ResponseProtocolConverter.ToResponseRequest`。
- 上游：始终 `stream=true`；非流式客户端由 usecase 聚合 Responses SSE 后转成 Anthropic Message。
- 流式：`ResponseToChatStreamConverter` 把 Responses 事件转成 Chat chunk，再交给 `OpenAIProtocolConverter.ToAnthropicSSEResponse` 输出 Anthropic SSE；结束时补 `message_stop`。
- 路由：`SelectCompatRoute` 在 Anthropic 入口的最后回退分支增加 `SupportOpenAIResponse`；优先级为 Native > ViaChat > ViaResponse。
- 审计/存储：上游协议记 `openai_response`；复用 `storeAnthropicFromMsg` 与 `recordModelCall`。
- 错误：转换失败按模型不存在返回；上游错误统一走 `ProxyErrorFromUpstream`，SSE 中断走 `WriteUpstreamSSEError`。

### 2. Chat/Responses → Anthropic 自动缓存

- 位置：`forwardChatViaAnthropic`、`forwardResponseViaAnthropic` 完成 DTO 转换、写库前。
- 开关：`GATEWAY_AUTO_CACHE_CONTROL`，默认 `false`。
- 跳过条件：客户端已设置任意 `cache_control`（顶层、system 块、消息块、工具定义）；估算前缀不足 4000 字符（约 1000 tokens）时跳过，避免为短请求支付缓存写入。
- 动作：设置顶层 `cache_control: {"type":"ephemeral"}`，由 Anthropic 侧自动放置断点；不指定 TTL。
- 只处理翻译路径；原生 Anthropic 入口完全不动，交给 Claude Code 等客户端自己管理。

### 3. 404 证据与主动探测

**证据写入**

- 触发：一次尝试最终失败且错误为 HTTP 404，响应体包含 `model_not_found` / `not_found_error`（或错误消息包含 model）。
- 存储：Redis `llm:model404:<endpointID>:<sha256(upstreamModel) 前16位>`，值为 upstream model，TTL 30 分钟。
- 清除：同一 `<endpointID, upstreamModel>` 任一次尝试成功即删除。
- 语义：短期的“模型可能不存在”提示，不是熔断；不影响 429/5xx 熔断状态。

**解析排序**

- 在既有调度排序之后，把有证据的候选稳定排到末尾；若全部候选都有证据，保持原顺序（fail-open），保证可用性。
- 读取失败一律视为无证据。

**主动探测 Cron**

- 默认启用，`CRON_MODEL_HEALTH_PROBE_ENABLED` 可关闭；每 10 分钟运行。
- 只扫描证据 key，单轮最多处理 100 个 key、最多发起 10 个探测。
- 只探测 api_key 端点；OAuth 端点跳过（订阅额度留给真实流量）。
- 端点能力选择：优先 OpenAI Chat（`max_tokens=1`），否则 Anthropic Messages（`max_tokens=1`），均不支持则跳过。
- 结果：2xx 删除证据；404 模型不存在刷新 TTL；其他结果保持原样。
- 探测使用 10s 超时与共享 HTTP 客户端，不写会话、不写调用审计。

## 风险与取舍

- Messages→Responses 丢弃 thinking 可能影响 Claude Code 的推理展示，但工具循环与文本仍可用；不做假映射。
- 自动缓存默认关闭，避免为一次性短请求增加 1.25x 缓存写入成本；开启后首轮成本上升、复用轮成本下降。
- 404 证据只针对 404，不覆盖 400 invalid model；宁可少标记，不误伤。
- 主动探测只碰 api_key 端点，订阅额度不会被探测消耗。

## 验证

- 单元测试：转换组合、Responses SSE→Anthropic SSE 链、自动缓存注入与跳过条件、证据读写/排序、探测结果分类。
- 回归：`go test ./test/unit/converter ./test/unit/llmproxy_usecase ./test/unit/endpoint_resolver ./test/unit/cache ./test/unit/cron`。
- 全量：`make test`、`make lint`。
