# Google 上游接入与原生转发

范围已于 2026-12-05 收窄：只做 Google 客户端 → 网关 → Google Interactions 兼容上游。不增加任何 OpenAI / Anthropic / Google 互转，也不补原有协议缺口。旧的四协议矩阵不再作为交付项。基线：e1b73c7c。

- 上游管理 API 与表单：Google Base URL、上游 API Key、Google Interactions 能力；允许 Google-only 端点，旧记录默认不支持，不改变既有端点行为。
- 对话主入口 POST /v1beta/interactions：按当前租户的模型别名解析，只选原生能力端点；上游凭据使用 x-goog-api-key。保留原始 JSON 未知字段与 SSE 事件，替换路由所需的模型，不把客户端凭据带到上游。非流式原生 JSON，流式按帧及时转发；中断不伪造完成。不执行后台作业、跨端点状态恢复或按 agent 选路。服务端状态引用若不能证明租户和端点归属，明确拒绝。
- 配套入口：POST /v1beta/models/{model}:countTokens 传给同一模型对应的 Google 上游，不用本地估算；GET /v1beta/models 返回当前调用方可用的 Google 模型别名，支持分页。
- 复用现有可见性、鉴权、配额、URL 安全校验、审计与计费。客户端取消、上游失败均正确收尾，密钥不能写入错误或日志。没有原生端点就报错，不回退其他协议。
- 用本地模拟上游验证入口、出站地址与头部、模型替换、非流式 / SSE、计数、列表及错误。无生产操作。协议参考：docs/google/{create_interaction,count_tokens,list_models}.md。
