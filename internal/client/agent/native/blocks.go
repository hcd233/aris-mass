package native

import (
	"regexp"
	"strings"
	"unicode"
)

var binaryDetail = regexp.MustCompile(binaryDetailExpression)

// 原生分段可以恰好切在凭据标识的任意位置，拼接后也未必有单词边界。
var joinedSecret = regexp.MustCompile(joinedSecretExpression)

func compactDetail(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return dropRune
		}
		return hideControl(r)
	}, ansiSequence.ReplaceAllString(value, emptyField))
}

// HasBinaryDetail 在清除控制序列和空白后检查完整详情，不能只检查未清洗的分片。
func HasBinaryDetail(value string) bool {
	return binaryDetail.MatchString(compactDetail(value))
}

// SafeDetailBlocks 只接收同一条目中已确认公开的完整文本块，按换行展示。
// 不依赖分段边界确定凭据起点；拼接视图可疑时整组遮盖，不拼回可能泄露的片段。
func SafeDetailBlocks(blocks []string) (text string, redacted, truncated bool) {
	flat := strings.Join(blocks, emptyField)
	check := compactDetail(flat)
	if binaryDetail.MatchString(check) {
		return redactedText, true, false
	}
	if len(blocks) > singleBlock {
		if joinedSecret.MatchString(check) {
			return redactedText, true, false
		}
		if _, hidden, cut := SafeDetail(flat); hidden {
			return redactedText, true, cut
		}
	}
	return SafeDetail(strings.Join(blocks, detailSeparator))
}
