package codex

import (
	"regexp"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
)

var internalField = regexp.MustCompile(`(?i)^(?:_?meta|details|env(?:ironment)?|config(?:uration)?|headers?|` +
	`image(?:url)?|data|blob|binary|base64|signature|encrypted[_-]?content|raw[_-]?reasoning|moderation|hidden|redacted)$`)

// 只接受完整的对象参数。包含内部记录的字段整体省略，保留独立的安全参数，再交由 SafePart 清洗凭据。
func arguments(raw sonic.NoCopyRawMessage) (*string, bool) {
	if len(raw) == 0 || string(raw) == jsonNull {
		return nil, false
	}
	var fields map[string]sonic.NoCopyRawMessage
	if sonic.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, true
	}
	var redacted bool
	for key, value := range fields {
		if internalField.MatchString(key) || native.HasBinaryDetail(key) || internalValue(value, 0) {
			delete(fields, key)
			redacted = true
		}
	}
	data, err := sonic.ConfigStd.Marshal(fields)
	if err != nil {
		return nil, true
	}
	return nonEmpty(string(data)), redacted
}

func internalValue(raw sonic.NoCopyRawMessage, depth int) bool {
	if len(raw) == 0 || depth > maxArgumentDepth {
		return true
	}
	switch raw[0] {
	case '{':
		var fields map[string]sonic.NoCopyRawMessage
		if sonic.Unmarshal(raw, &fields) != nil {
			return true
		}
		for key, value := range fields {
			if internalField.MatchString(key) || native.HasBinaryDetail(key) || internalValue(value, depth+1) {
				return true
			}
		}
	case '[':
		return internalArray(raw, depth)
	case '"':
		var text string
		return sonic.Unmarshal(raw, &text) != nil || native.HasBinaryDetail(text)
	}
	return false
}

// 非字符串也要递归检查，但不能隔断同一数组的分段凭据或图片。
func internalArray(raw sonic.NoCopyRawMessage, depth int) bool {
	var values []sonic.NoCopyRawMessage
	if sonic.Unmarshal(raw, &values) != nil {
		return true
	}
	argv := make([]string, 0, len(values))
	for _, value := range values {
		if internalValue(value, depth+1) {
			return true
		}
		if value[0] != '"' {
			continue
		}
		var text string
		if sonic.Unmarshal(value, &text) != nil {
			return true
		}
		argv = append(argv, text)
	}
	if len(argv) < 2 {
		return false
	}
	_, hidden, _ := native.SafeDetailBlocks(argv)
	return hidden
}
