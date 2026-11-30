# 项目模型

> **使用场景**：需要理解项目架构、启动链路、请求链路、依赖注入、LLM 代理分层、优雅关闭时加载。

- Go `1.25.1` 后端，提供 LLM 代理网关、用户、API Key、会话管理。
- 服务端入口：`cmd/server/main.go` → `execute()` → `cmd/server/server.go` 的 `server start`；客户端入口位于 `cmd/client/`。
- 启动链路：database、Redis、共享 HTTP Client、Pond 协程池 → `inflight.InitTracker()` → cron（5 个模块，CronRegistryEntry 模式，含 think-extract）→ Fiber 中间件链（Trace → Compress → Log → Recover → Metrics → Inflight → Guard → CORS → Locale；开发环境附加 Fgprof）→ 可选 `/docs` → API 路由。
- 后端排障日志按 `traceID` 关联入口、上游、流消费和落库。字段与脱敏约定见[后端日志规范](../superpowers/specs/2026-11-21-backend-logging-design.md)。
- 请求链路：Fiber 中间件 → Huma 路由 → handler → application usecase/command → domain service → infrastructure repository/transport。
- 依赖注入：`go.uber.org/fx`。`internal/bootstrap/container.go` 的 `BuildFxAppOptions` 组合 `internal/bootstrap/modules/` 下的 Infra / Cron / Repository / Application / Handler 五个 `fx.Module`；Provider 直接引用各层返回 port 接口的构造器，需要接口绑定或命名实例时用 `fx.Annotate`。`test/unit/bootstrap` 用 `fx.ValidateApp` 守护依赖图。
- LLM 代理分层：`application/llmproxy/usecase` 编排端点查找、转换、代理和存储；`infrastructure/transport` 做 HTTP/SSE 传输；`application/llmproxy/converter` 做 DTO 映射。
- 模型路由和代理 Key 由数据库驱动；运行配置来自 Viper 和 `env/api.env`。
- 消息图片外置：落库任务（`pool/store_pool.go`）先用 `vo.NeutralizeImageRefs` 清洗客户端自带的内部引用。外置器在 `blobs` 持久化原图后才生成 `aris-blob:sha256:<hex>` 引用，消息事务锁定可引用的记录后提交。独立上传池按 ID 读取图片并压缩上传到 S3 兼容对象存储，失败由 `BlobUploadRetryCron` 补传。`SoftDeletePurgeCron` 在硬删 message 的事务中记录清理候选，复查无引用后删除对象，可重试已认领的记录。存量由 `server object migrate` 同步迁移，图片通过 `blob.ImageReader` 供详情页和 NDJSON 导出读取。
- 优雅关闭：接收 SIGINT/SIGTERM → 8 步顺序关闭（停止 cron → 停止协程池 → draining 拒绝新请求 → 等待进行中请求 → 关闭 HTTP Server → 同步日志 → 关闭 DB → 关闭 Redis）。K8s 部署用 `terminationGracePeriodSeconds: 660` + `preStop: sleep 10` 配合 `/ready` 探针实现无损下线。
