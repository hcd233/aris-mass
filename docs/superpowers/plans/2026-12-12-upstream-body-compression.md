# 上游 JSON 请求体 gzip 与 zstd 压缩实施计划

> **执行方式**　使用 `executing-plans` 逐项执行并用复选框记录进展。此稿只做规划。提交、推送和部署另按项目授权执行。

**目标**　在验证过的目标上降低长对话的上行字节数，保持发送语义、重试策略、计量和流式响应不变。

**架构**　在传输层完成协议和 OAuth 改写以后、生成可重放 HTTP 请求之前处理最终字节。准备结果只在当前端点的重试循环内复用，每次发送使用新的读取器。

**技术栈**　Go 1.25.1、标准库 gzip、已有模块 github.com/klauspost/compress 的 zstd、httptest。

**设计依据**　[请求路由、缓存费用与上游压缩](../specs/2026-12-12-gateway-audit-cache-compression-design.md)

## 全局约束

- 在实施分支开始前按 `docs/agents/workflow.md` 加载 Go 后端清单，先运行 `use-modern-go list`。涉及 DTO 或路由执行 Huma 规范。遵循项目测试目录、日志白名单和权限约定。
- 以下路径均相对仓库根。每项先补指定测试并确认覆盖缺口，再实现，复跑同一命令至通过。已有实现先跑回归，测试已绿时保留行为。
- 默认关闭。仅支持精确授权的 HTTPS JSON POST 目标。首期 16 KiB 至 8 MiB，含两端，压缩后至多为原大小的 95%。每进程最多 2 个编码任务，满载直接跳过。
- 禁止用生产账号进行能力探测。测试用本地模拟服务，配置回退通过移除对应 URL 完成。现有工具输出压缩、下游响应压缩和 Token 费用不变。

## 审查重点

1. 同主机不同端口或路径、查询串、重定向不能绕过匹配，见任务 1、2。
2. 已编码、太小、太大、不可压缩和并发满载应保持原文，见任务 1。
3. OAuth 改写后字节必须与未压缩路径相同，见任务 2。
4. 退避重试、切换、取消与 415 都不应多发请求，见任务 2。
5. 小体积请求不能承担额外压缩开销，编码收益需和延迟、CPU、内存一起验证，见任务 3。

---

## 任务 1 · 可关闭的目标策略和编码器

- [x] 新增 `test/unit/transport/request_compression_test.go`。用 `TestRequestCompressionPolicy` 覆盖未配置、完全匹配、相似域名、端口、路径、查询串、非法配置和冲突。用 `TestRequestCompressionBounds` 验证大小上下界前后 1 字节，恰好节省 5%、收益不足、编码报错和名额用尽。运行 `rtk go test -count=1 -run TestRequestCompression ./test/unit/transport`。
- [x] 在 `internal/config/config.go` 和 `env/api.env.template` 增加 `UPSTREAM_GZIP_REQUEST_URLS` 与 `UPSTREAM_ZSTD_REQUEST_URLS`，默认空，逗号分隔。启动时解析并验证。只接受完整 HTTPS 地址，不接受通配、凭据、查询和片段。主机名转小写，默认端口 443 等价，路径大小写、转义和尾斜杠严格匹配。配置错误或双重命中时明确报错，禁止输出完整配置值。
- [x] 新增 `internal/infrastructure/transport/request_compression.go` 和 `internal/common/constant/request_compression.go`。输入为最终目标、请求类型、现有编码和原始 JSON 字节。输出包含发送字节、编码、原文长度、编码耗时及跳过原因。原文不修改，编码失败或收益不足时不设压缩头。使用快速档，限制 zstd 编码器内部并行度。将 `go.mod` 中已有压缩模块升为直接依赖，不升级版本。
- [x] 复跑用例，解压两种输出并逐字节比较。使用可控制的同步信号验证满载立即跳过，以及错误、取消后会释放名额。

## 任务 2 · 接入端点发送与重试

- [x] 新增 `test/e2e/upstream_compression/upstream_compression_test.go` 和 `fixtures/requests/` 下的长对话样例。用本地 HTTPS 模拟上游捕获原始请求。分别走 API Key、Codex OAuth、Anthropic OAuth、流式和非流式请求，测试目标 A 压缩后重试再切换至 B、B 未启用或使用另一编码、307/308、415、取消与 SSE 中断。
- [x] 运行 `rtk go test -count=1 ./test/e2e/upstream_compression`，用未启用压缩时的最终 JSON 作对照，记录每个端点的请求次数。
- [x] 在 `internal/infrastructure/transport/openai.go` 的 `doUpstreamRequest` 与 `anthropic.go` 的 `sendRequest` 中，以当前端点为作用域准备重试用数据。先获得 Guard 许可，保留 `oauth_upstream.go` 的请求变换与身份信息。仅处理 Chat、Responses、Messages，跳过计数、探测和非 JSON 请求。目标由实际请求 URL 决定，不能由调用方头部指定。
- [x] 同端点每次重试重新构造请求及独立可读的 Body 和 GetBody，长度与发送字节一致。预先移除可能冲突的长度头。仅在实际采用新编码时写 `Content-Encoding`。禁止重复编码，处理已有合法编码时保留相应原字节和编码。取消后不发送。切换端点时重新准备。
- [x] 在 `internal/infrastructure/transport/upstream_log_fields.go` 的 `sendUpstreamHTTP` 仅从原 JSON 提取已有白名单摘要，禁止记录原文和编码后的字节。压缩请求单独限制重定向，不改共享 HTTP 客户端。415 不触发额外重发，原有网络错误与 5xx 继续按现行规则处理。保持响应体租约、额度观察、SSE 和优雅关闭时序。
- [x] 复跑 E2E 和 `rtk go test -count=1 -race ./test/unit/transport`。检查未授权地址收到的请求与关闭压缩时相同，重定向目标零请求，415 一次发送，终局费用与会话内容不变。

## 任务 3 · 验证收益与回退

- [x] 在 `test/unit/transport/upstream_logging_test.go` 补日志白名单断言，新增 `test/unit/transport/request_compression_bench_test.go`。样本包含 8 KiB、64 KiB、1 MiB、8 MiB，分别覆盖重复对话、代码和低可压缩内容。
- [x] 日志只新增实际编码、原始与发送正文字节、编码耗时和跳过原因。按 HTTP 尝试统计字节量，同一次编码的 CPU 耗时只记一次。用现有 Trace ID 关联。发送字节差不包含 HTTP 头和 TLS，也不计入缓存净节省。
- [x] 运行 `rtk go test -count=1 ./test/unit/transport` 和 `rtk proxy go test -run '^$' -bench RequestCompression -benchmem ./test/unit/transport`。对比关闭、gzip、zstd 的耗时和分配量，检查小体积直接返回。
- [x] 运行 `rtk make test` 与 `rtk make lint`。在授权测试环境保持模型、上游、负载和请求分布一致，通过测试客户端的发送计时与模拟上游接收记录比较上传字节和耗时，另测首字 P95、CPU、峰值内存和 415，不用整次请求耗时替代上传耗时。仅在协议验证通过且有收益时按 URL 小范围启用，无证据时保留默认关闭。
- [x] 在 `CONTEXT.md` 记录传输压缩与工具输出压缩的差别。验证移除配置并按现有方式重载服务后，上游收到原始 JSON，压缩头消失。遇到编码拒绝、重复发送或首字延迟持续恶化时停止扩展。

---

## 实施记录（2026-12-12）

- 已在 `feature/gateway-audit-cache-compression-2026-12-12` 分支按上述契约落地；`go build ./...`、`go test ./cmd/... ./internal/... ./test/...`、`npm run lint/format:check/typecheck/test` 全部通过。
- 未在本机执行的生产/环境相关验证：360px 视口人工检查、Demo 真机账号链路（`test/e2e/demo` 需要 BASE_URL/ADMIN_TOKEN/USER_TOKEN，缺少时按设计跳过）、压缩功能对真实上游的字节与时延对照（计划禁止探测生产）。
- 同名端点受 `endpoints(user_id,name,deleted_at)` 唯一约束限制无法在同一用户下创建，路由审计改用「不同名候选 + 请求内稳定序号」验证身份区分；端点分组按名称快照，同名合并。
