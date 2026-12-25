package i18n

import "time"

const (
	english            = "en"
	chinese            = "zh"
	unset              = ""
	overrideEnv        = "ARIS_LANG"
	allEnv             = "LC_ALL"
	messagesEnv        = "LC_MESSAGES"
	langEnv            = "LANG"
	encodingSeparator  = "."
	modifierSeparator  = "@"
	scriptSeparator    = "-"
	regionSeparator    = "_"
	languageTagPattern = `(?i)^(c|[a-z]{2,8}([-_][a-z0-9]{1,8})*)$`
)

const (
	darwin            = "darwin"
	defaultsPath      = "/usr/bin/defaults"
	readPreference    = "read"
	globalDomain      = "-g"
	languagesKey      = "AppleLanguages"
	preferenceTimeout = 250 * time.Millisecond
	listStart         = "("
	listEnd           = ")"
	itemSeparator     = ","
	itemQuote         = `"`
)
