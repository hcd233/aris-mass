// Package enum provides common enums for the application.
package enum

// ==================== Anthropic Message Types ====================

// AnthropicMessageType Anthropic Message 对象的 type 字段值
type AnthropicMessageType = string

const (
	// AnthropicMessageTypeMessage message 对象
	AnthropicMessageTypeMessage AnthropicMessageType = "message"
)

// ==================== Anthropic Cache Control ====================

// AnthropicCacheControlTypeEphemeral Anthropic 自动提示词缓存的顶层 type 值
const AnthropicCacheControlTypeEphemeral = "ephemeral"

// ==================== Anthropic SSE Event Types ====================

// AnthropicSSEEventType Anthropic SSE 事件类型
type AnthropicSSEEventType = string

const (
	// AnthropicSSEEventTypeMessageStart message_start 事件
	AnthropicSSEEventTypeMessageStart AnthropicSSEEventType = "message_start"

	// AnthropicSSEEventTypeContentBlockStart content_block_start 事件
	AnthropicSSEEventTypeContentBlockStart AnthropicSSEEventType = "content_block_start"

	// AnthropicSSEEventTypeContentBlockDelta content_block_delta 事件
	AnthropicSSEEventTypeContentBlockDelta AnthropicSSEEventType = "content_block_delta"

	// AnthropicSSEEventTypeContentBlockStop content_block_stop 事件
	AnthropicSSEEventTypeContentBlockStop AnthropicSSEEventType = "content_block_stop"

	// AnthropicSSEEventTypeMessageDelta message_delta 事件
	AnthropicSSEEventTypeMessageDelta AnthropicSSEEventType = "message_delta"

	// AnthropicSSEEventTypeMessageStop message_stop 事件
	AnthropicSSEEventTypeMessageStop AnthropicSSEEventType = "message_stop"

	// AnthropicSSEEventTypeError error 事件（流中错误，如优雅退出断流）
	AnthropicSSEEventTypeError AnthropicSSEEventType = "error"

	// AnthropicSSEEventTypePing ping 心跳事件
	AnthropicSSEEventTypePing AnthropicSSEEventType = "ping"
)

// ==================== Anthropic Content Block Types ====================

// AnthropicContentBlockType Anthropic 内容块类型
type AnthropicContentBlockType = string

const (
	// AnthropicContentBlockTypeText 文本内容块
	AnthropicContentBlockTypeText AnthropicContentBlockType = "text"

	// AnthropicContentBlockTypeThinking 思考内容块
	AnthropicContentBlockTypeThinking AnthropicContentBlockType = "thinking"

	// AnthropicContentBlockTypeRedactedThinking 编辑后的思考内容块
	AnthropicContentBlockTypeRedactedThinking AnthropicContentBlockType = "redacted_thinking"

	// AnthropicContentBlockTypeToolUse 工具使用内容块
	AnthropicContentBlockTypeToolUse AnthropicContentBlockType = "tool_use"

	// AnthropicContentBlockTypeServerToolUse 服务器工具使用内容块
	AnthropicContentBlockTypeServerToolUse AnthropicContentBlockType = "server_tool_use"

	// AnthropicContentBlockTypeToolResult 工具结果内容块
	AnthropicContentBlockTypeToolResult AnthropicContentBlockType = "tool_result"

	// AnthropicContentBlockTypeImage 图片内容块
	AnthropicContentBlockTypeImage AnthropicContentBlockType = "image"

	// AnthropicContentBlockTypeDocument 文档内容块
	AnthropicContentBlockTypeDocument AnthropicContentBlockType = "document"

	// AnthropicContentBlockTypeSearchResult 搜索结果内容块
	AnthropicContentBlockTypeSearchResult AnthropicContentBlockType = "search_result"

	// AnthropicContentBlockTypeContainerUpload 容器上传内容块
	AnthropicContentBlockTypeContainerUpload AnthropicContentBlockType = "container_upload"

	// AnthropicContentBlockTypeWebSearchToolResult Web搜索工具结果内容块
	AnthropicContentBlockTypeWebSearchToolResult AnthropicContentBlockType = "web_search_tool_result"

	// AnthropicContentBlockTypeCodeExecutionToolResult 代码执行工具结果内容块
	AnthropicContentBlockTypeCodeExecutionToolResult AnthropicContentBlockType = "code_execution_tool_result"

	// AnthropicContentBlockTypeWebFetchToolResult Web获取工具结果内容块
	AnthropicContentBlockTypeWebFetchToolResult AnthropicContentBlockType = "web_fetch_tool_result"
)

// ==================== Anthropic Stop Details Types ====================

// AnthropicStopDetailsType Anthropic stop_details 类型
type AnthropicStopDetailsType = string

const (
	// AnthropicStopDetailsTypeRefusal 拒绝停止详情（策略违规拦截）
	AnthropicStopDetailsTypeRefusal AnthropicStopDetailsType = "refusal"
)

// ==================== Anthropic Delta Types ====================

// AnthropicDeltaType Anthropic Delta 类型
type AnthropicDeltaType = string

const (
	// AnthropicDeltaTypeTextDelta 文本增量
	AnthropicDeltaTypeTextDelta AnthropicDeltaType = "text_delta"

	// AnthropicDeltaTypeThinkingDelta 思考增量
	AnthropicDeltaTypeThinkingDelta AnthropicDeltaType = "thinking_delta"

	// AnthropicDeltaTypeInputJSONDelta 输入JSON增量
	AnthropicDeltaTypeInputJSONDelta AnthropicDeltaType = "input_json_delta"

	// AnthropicDeltaTypeSignatureDelta 签名增量
	AnthropicDeltaTypeSignatureDelta AnthropicDeltaType = "signature_delta"
)
