// Package i18n 只选择客户端展示语言，不参与配置、协议或机器输出。
package i18n

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

var (
	validTag        = regexp.MustCompile(languageTagPattern)
	processLanguage = sync.OnceValue(detect)
)

// Text 在构造命令树时首次确定进程语言，后续调用不再读取环境或系统偏好。
func Text(en, zh string) string {
	if processLanguage() == chinese {
		return zh
	}
	return en
}

// Resolve 按显式语言、系统首选、POSIX locale 的优先级选择语言，未知语言回退英文。
func Resolve(override, preferred, lcAll, lcMessages, lang string) string {
	switch value := strings.ToLower(strings.TrimSpace(override)); value {
	case chinese, english:
		return value
	}
	tag := stripLocale(preferred)
	if !validTag.MatchString(tag) {
		tag = stripLocale(cmp.Or(strings.TrimSpace(lcAll), strings.TrimSpace(lcMessages), lang))
	}
	if validTag.MatchString(tag) {
		tag, _, _ = strings.Cut(tag, scriptSeparator)
		tag, _, _ = strings.Cut(tag, regionSeparator)
		if strings.EqualFold(tag, chinese) {
			return chinese
		}
	}
	return english
}

func stripLocale(value string) string {
	value, _, _ = strings.Cut(strings.TrimSpace(value), encodingSeparator)
	value, _, _ = strings.Cut(value, modifierSeparator)
	return value
}

func detect() string {
	override := strings.ToLower(strings.TrimSpace(os.Getenv(overrideEnv)))
	var preferred string
	if runtime.GOOS == darwin && override != english && override != chinese {
		preferred = macOSLanguage()
	}
	return Resolve(
		override,
		preferred,
		os.Getenv(allEnv),
		os.Getenv(messagesEnv),
		os.Getenv(langEnv),
	)
}

func macOSLanguage() string {
	ctx, cancel := context.WithTimeout(context.Background(), preferenceTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, defaultsPath, readPreference, globalDomain, languagesKey).Output()
	if err != nil {
		return unset
	}
	// defaults 的数组格式为 ("zh-Hans-CN", en)，仅取第一项，绝不执行输出内容。
	list, opened := strings.CutPrefix(strings.TrimSpace(string(out)), listStart)
	list, closed := strings.CutSuffix(list, listEnd)
	if !opened || !closed {
		return unset
	}
	first, _, _ := strings.Cut(list, itemSeparator)
	first = strings.TrimSpace(first)
	if value, quoted := strings.CutPrefix(first, itemQuote); quoted {
		if value, ok := strings.CutSuffix(value, itemQuote); ok {
			return value
		}
		return unset
	}
	return first
}
