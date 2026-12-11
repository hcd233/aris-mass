package converter

import (
	"strings"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
)

// ApplyAutoCacheControl 为翻译到 Anthropic 的请求注入顶层 ephemeral 缓存断点。
//
// 仅在调用方已确认开关开启时调用。客户端自带任意 cache_control（顶层、system、
// 消息块或工具）时保持原样；预估前缀过短时跳过，避免一次性短请求承担缓存写入成本。
// 返回是否实际注入。
func ApplyAutoCacheControl(req *dto.AnthropicCreateMessageReq) bool {
	if req == nil || req.CacheControl != nil || hasAnthropicCacheControl(req) {
		return false
	}
	if estimateAnthropicPrefixChars(req) < constant.AutoCacheControlMinPrefixChars {
		return false
	}
	req.CacheControl = &dto.CacheControl{Type: enum.AnthropicCacheControlTypeEphemeral}
	return true
}

func hasAnthropicCacheControl(req *dto.AnthropicCreateMessageReq) bool {
	if contentHasCacheControl(req.System) {
		return true
	}
	for _, msg := range req.Messages {
		if msg != nil && contentHasCacheControl(msg.Content) {
			return true
		}
	}
	for _, tool := range req.Tools {
		if tool != nil && tool.CacheControl != nil {
			return true
		}
	}
	return false
}

func contentHasCacheControl(content *dto.AnthropicMessageContent) bool {
	if content == nil {
		return false
	}
	for _, block := range content.Blocks {
		if block != nil && block.CacheControl != nil {
			return true
		}
	}
	return false
}

func estimateAnthropicPrefixChars(req *dto.AnthropicCreateMessageReq) int {
	chars := contentTextChars(req.System)
	for _, msg := range req.Messages {
		if msg != nil {
			chars += contentTextChars(msg.Content)
		}
	}
	for _, tool := range req.Tools {
		if tool == nil {
			continue
		}
		chars += len(strings.TrimSpace(derefString(tool.Name)))
		chars += len(strings.TrimSpace(derefString(tool.Description)))
		if tool.InputSchema != nil {
			if raw, err := sonic.Marshal(tool.InputSchema); err == nil {
				chars += len(raw)
			}
		}
	}
	return chars
}

func contentTextChars(content *dto.AnthropicMessageContent) int {
	if content == nil {
		return 0
	}
	chars := len(content.Text)
	for _, block := range content.Blocks {
		if block == nil {
			continue
		}
		chars += len(derefString(block.Text))
		chars += len(derefString(block.Thinking))
	}
	return chars
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
