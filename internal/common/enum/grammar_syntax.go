// Package enum provides common enums for the application.
package enum

// GrammarSyntax 语法定义语法类型
type GrammarSyntax = string

const (

	// GrammarSyntaxLark Lark语法
	GrammarSyntaxLark GrammarSyntax = "lark"

	// GrammarSyntaxRegex 正则表达式语法
	GrammarSyntaxRegex GrammarSyntax = "regex"
)
