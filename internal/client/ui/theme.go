// Package ui 提供 aris 客户端 TUI 的主题 token 与共享渲染组件。
package ui

import (
	"os"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// 所有共享组件（包括 huh 和面板）都遵守 NO_COLOR，即使该变量为空。
func init() {
	if _, off := os.LookupEnv(noColorEnv); off {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
}

// 语义色（明暗终端自适应）
var (
	colorPrimary = lipgloss.AdaptiveColor{Light: clientUIColorPrimaryLight, Dark: clientUIColorPrimaryDark}
	colorSuccess = lipgloss.AdaptiveColor{Light: clientUIColorSuccessLight, Dark: clientUIColorSuccessDark}
	colorWarning = lipgloss.AdaptiveColor{Light: clientUIColorWarningLight, Dark: clientUIColorWarningDark}
	colorError   = lipgloss.AdaptiveColor{Light: clientUIColorErrorLight, Dark: clientUIColorErrorDark}
	colorMuted   = lipgloss.AdaptiveColor{Light: clientUIColorMutedLight, Dark: clientUIColorMutedDark}
)

// HuhTheme 返回与 ui 主题对齐的 huh 表单主题
func HuhTheme() *huh.Theme {
	theme := huh.ThemeCharm()
	theme.Focused.Title = theme.Focused.Title.Foreground(colorPrimary)
	theme.Focused.NoteTitle = theme.Focused.NoteTitle.Foreground(colorPrimary)
	theme.Focused.SelectSelector = theme.Focused.SelectSelector.Foreground(colorPrimary)
	theme.Focused.FocusedButton = theme.Focused.FocusedButton.Background(colorPrimary)
	theme.Focused.ErrorIndicator = theme.Focused.ErrorIndicator.Foreground(colorError)
	theme.Focused.ErrorMessage = theme.Focused.ErrorMessage.Foreground(colorError)
	return theme
}

// Prompt、Hint、Success、Warning 共用当前终端的语义色，NO_COLOR 下仍保留文字标志。
func Prompt(s string) string  { return tone(s, colorPrimary) }
func Hint(s string) string    { return tone(s, colorMuted) }
func Success(s string) string { return tone(s, colorSuccess) }
func Warning(s string) string { return tone(s, colorWarning) }
func tone(s string, color lipgloss.TerminalColor) string {
	if _, off := os.LookupEnv(noColorEnv); off {
		return s
	}
	return lipgloss.NewStyle().Foreground(color).Render(s)
}
