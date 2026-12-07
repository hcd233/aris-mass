# Google 原生转发实施计划

目标：按 ../specs/2026-12-05-google-protocol-interop-design.md 接入 Google-only API Key 端点，不增加任何协议转换。技术栈沿用 Go 1.25.1、Fiber/Huma、GORM、现有 HTTP/流式组件和 React。

全局约束：凭据和 URL 分层、既有租户边界和旧协议路由不变；不接生产环境、不提交。使用独立工作树。每部分先写失败测试再实施，最后集成回归。

- [x] **端点配置**：从 internal/dto/endpoint.go、internal/application/endpoint/{port,command}、internal/domain/llmproxy/aggregate/endpoint.go、internal/infrastructure/{database/model/endpoint.go,repository/endpoint_repository.go} 到管理列表，增加 googleBaseURL、supportGoogleInteraction（默认 false），复用现有 URL 校验。公开读取器和凭据脱敏不退化。验证 Google-only 创建/更新、旧端点不变、订阅端点不能篡改。
- [x] **管理页**：web/src/app/(dashboard)/upstream/{endpoint-form.ts,endpoint-dialog.tsx} 及 API 类型、已有展示/中英文词条支持录入编辑和显示；单测创建和编辑的 payload，格式与既有协议一致。
- [x] **原生请求**：新增 internal/application/llmproxy/usecase/google.go、internal/infrastructure/transport/google.go，对照 docs/google。仅从租户的 Google 原生候选获取 base URL/key，保留未知 body 字段，仅替换模型，禁止动态方法或目标 URL。POST interactions 透明转发 JSON/SSE，POST 计数采用真实上游响应；不向其他端点重放已经开始的生成。独立测试模型替换、密钥隔离、非流式/终态/断流、未支持的状态字段。
- [x] **对外入口与验证**：在现有代理命名空间下挂 /api/google/v1beta，注册 interactions、models/{model}:countTokens、models。以 Google header 解析网关 key，复用现有鉴权和推理限流。模型列表仅包含可调用 Google 别名；分页和请求失败不得返回假成功。装配与本地模拟上游 E2E，运行后端、前端受影响回归。无需外部 Google 凭据。

重点检查：拒绝跨租户状态引用；路径不是任意转发；出站不透传用户凭据；上游流先失败/流中断分开处理；不按累计事件重复入账。

## 本地验收

- 管理端创建、编辑与回读，Google-only 端点不自动启用 OpenAI，且其他租户不可见。
- 真正的网关 HTTP 路由，使用测试网关 Key，经本地上游验证 JSON、SSE、countTokens、列表和错误；含截断 JSON、17 MiB 非流式计费、限流上报以及上游回响应头前和开始发流后两种静默断连。
- 本次不做 MR、提交、推送或部署。不使用真实供应商密钥；本地验证不等于线上已可用。
