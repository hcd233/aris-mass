package native

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bytedance/sonic"
)

var (
	ansiSequence = regexp.MustCompile(`\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`)
	secretKey    = regexp.MustCompile(`(?i)(?:^key$|api[-_ .]?key|access[-_ .]?key|private[-_ .]?key|` +
		`secret|pass(?:word|wd|phrase)|pwd|token|auth(?:orization)?|cookie|signature|credential)`)
	secretText = regexp.MustCompile(`(?i)(?:` +
		`(?:api[-_ .]?key|access[-_ .]?key|private[-_ .]?key|secret|pass(?:word|wd|phrase)|pwd|` +
		`token|auth(?:orization)?|cookie|signature|credential|\bkey)["'\\]*\s*[:=]|` +
		// -u 用户名可含空格和转义引号。检查 JSON 原文时，不跨字符串寻找口令分隔符。
		`(?:^|[\s"'])-u(?:[\s"']|$|(?:[^":]|\\")*:)|` +
		`--(?:[\w.-]+[-_.])?(?:api[-_]?key|key|password|passwd|passphrase|token|secret|auth|user)\b|` +
		`\b(?:bearer|basic)(?:\s+|["']\s*,)|\b(?:token|password|api[-_ ]?key)\s+|` +
		`\b(?:sk[-_]|gh[pousr]_|github_pat_|xox[baprs]-|AKIA|AIza|eyJ[\w-]+\.)[\w.-]+|` +
		`-----BEGIN [A-Z ]*PRIVATE KEY-----|://[^/\s]*@)`)
	authScheme   = regexp.MustCompile(`(?i)\b(?:bearer|basic)\s*$`)
	redactedJSON = sonic.NoCopyRawMessage(`"` + redactedText + `"`)
)

// SafeDetail 只接受完整的可见参数、文本结果或公开思考。禁止对增量逐片调用再拼接。
func SafeDetail(value string) (text string, redacted, truncated bool) {
	if len(value) > maxLine || !utf8.ValidString(value) {
		return redactedText, true, len(value) > maxLine
	}
	text, redacted = cleanDetail(value, 0)
	if text != value && HasBinaryDetail(text) {
		return redactedText, true, false
	}
	if len(text) > maxDetailBytes {
		// 截断后只是展示预览，队列复核时不应再按待解析的 JSON 对象处理。
		trimmed := strings.TrimSpace(text)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			return jsonPreview + prefix(text, maxDetailBytes-len(jsonPreview)), redacted, true
		}
		return strings.Clone(prefix(text, maxDetailBytes)), redacted, true
	}
	return text, redacted, false
}

func hideControl(r rune) rune {
	if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
		return -1
	}
	return r
}

func cleanDetail(value string, depth int) (string, bool) {
	if depth > maxDetailDepth || strings.Contains(value, oscPrefix) || strings.ContainsRune(value, '\u009d') {
		return redactedText, true
	}
	if HasBinaryDetail(value) {
		return redactedText, true
	}
	text := strings.Map(hideControl, ansiSequence.ReplaceAllString(value, ""))
	trimmed := strings.TrimSpace(text)
	check := text
	var hidden bool
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		clean, changed := cleanJSON(sonic.NoCopyRawMessage(trimmed), depth, false)
		if changed {
			text, hidden = string(clean), true
			// 仍复核整个重编码结果；仅在检测副本中跳过已替换的值，避免敏感键遮掉正常相邻字段。
			check = strings.ReplaceAll(text, `:"`+redactedText+`"`, "")
		}
	} else {
		// 命令或已解码的单个 argv 中，引号不是 JSON 边界。等长替换只用于检测，保留原文偏移。
		check = strings.ReplaceAll(text, `"`, `'`)
	}
	// 不猜测未闭合引号、换行或 shell 转义的结束位置；保留安全前缀，隐去其余内容。
	if match := secretText.FindStringIndex(check); match != nil {
		if hidden {
			return redactedText, true
		}
		return text[:match[0]] + redactedText, true
	}
	if strings.ContainsAny(check, lineWhitespace) && secretText.MatchString(strings.Join(strings.Fields(check), "")) {
		return redactedText, true
	}
	if strings.Contains(check, "%") {
		if decoded, err := url.QueryUnescape(check); err == nil && secretText.MatchString(decoded) {
			return redactedText, true
		}
	}
	return text, hidden || text != value
}

func cleanObject(raw sonic.NoCopyRawMessage, depth int) (sonic.NoCopyRawMessage, bool) {
	var fields map[string]sonic.NoCopyRawMessage
	if sonic.Unmarshal(raw, &fields) != nil {
		return redactedJSON, true
	}
	var changed bool
	for key, value := range fields {
		if strings.Map(hideControl, key) != key || secretText.MatchString(key) {
			return redactedJSON, true
		}
		if secretKey.MatchString(key) {
			fields[key], changed = redactedJSON, true
			continue
		}
		clean, hidden := cleanJSON(value, depth+1, false)
		fields[key], changed = clean, changed || hidden
	}
	if changed {
		data, err := sonic.ConfigStd.Marshal(fields)
		if err != nil {
			return redactedJSON, true
		}
		return data, true
	}
	return raw, false
}

// 单独解析 JSON 字符串和键名，避免转义拼接绕过识别。结构不完整时宁可省略整个值。
func cleanJSON(raw sonic.NoCopyRawMessage, depth int, hasNextArg bool) (sonic.NoCopyRawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if depth > maxDetailDepth || len(raw) == 0 {
		return redactedJSON, true
	}
	switch raw[0] {
	case '{':
		return cleanObject(raw, depth)
	case '[':
		var values []sonic.NoCopyRawMessage
		if sonic.Unmarshal(raw, &values) != nil {
			return redactedJSON, true
		}
		for i, value := range values {
			// 参数名和值可能分居不同数组元素，不能只遮住参数名。
			if _, hidden := cleanJSON(value, depth+1, i+1 < len(values)); hidden {
				return redactedJSON, true
			}
		}
	case '"':
		var value string
		if sonic.Unmarshal(raw, &value) != nil {
			return redactedJSON, true
		}
		if hasNextArg && authScheme.MatchString(value) {
			return redactedJSON, true
		}
		if _, hidden := cleanDetail(value, depth+1); hidden {
			return redactedJSON, true
		}
	}
	return raw, false
}
