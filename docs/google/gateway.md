# 通过 Aris 使用 Google Interactions

1. 在上游管理中新建 API Key 端点，启用 Google Interactions，填写 **Google 版本根 URL**（官方服务为 `https://generativelanguage.googleapis.com/v1beta`）和上游 API Key。不需要填写 OpenAI 或 Anthropic 地址。
2. 把启用的模型别名绑定到该端点。例如，客户端使用别名 `my-gemini`，端点配置填实际 Google 模型 ID。
3. 客户端只持有 **Aris 网关 API Key**，通过请求头发送；不要把上游密钥分发给客户端，也不要把 Key 放入 URL。

以下示例假设已设置环境变量 ARIS_ORIGIN（网关 origin，不含 API 路径）和 ARIS_API_KEY。将示例模型别名替换为实际配置。

~~~sh
curl -sS "$ARIS_ORIGIN/api/google/v1beta/models" \
  -H "x-goog-api-key: $ARIS_API_KEY"

curl -sS "$ARIS_ORIGIN/api/google/v1beta/interactions" \
  -H "x-goog-api-key: $ARIS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"my-gemini","input":"你好","store":false}'

curl -N "$ARIS_ORIGIN/api/google/v1beta/interactions" \
  -H "x-goog-api-key: $ARIS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"my-gemini","input":"你好","store":false,"stream":true}'

curl -sS "$ARIS_ORIGIN/api/google/v1beta/models/my-gemini:countTokens" \
  -H "x-goog-api-key: $ARIS_API_KEY" -H 'Content-Type: application/json' \
  -d '{"contents":[{"parts":[{"text":"你好"}]}]}'
~~~

本入口按模型路由，仅处理原生 Interactions、模型列表和 token 计数。客户端用请求头鉴权，不接受 URL 中的 `key`。依赖既有上游会话或文件检索库的请求目前会被拒绝；没有 Google 能力的模型不会回退到其他协议。它不是 OpenAI 兼容层，也不提供旧版 generateContent、托管 agent 或后台任务接口。

协议参考：[创建交互](create_interaction.md) · [计数](count_tokens.md) · [模型列表](list_models.md)。
