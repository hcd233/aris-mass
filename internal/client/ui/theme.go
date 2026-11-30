// Package ui 提供 aris 客户端 TUI 的主题 token 与共享渲染组件。
package ui

import (
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
)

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
