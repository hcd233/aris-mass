package ui

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/constant"
)

// StepHeader 渲染向导步骤标题，如 "[1/4] Connect to server"
func StepHeader(step, total int, title string) string {
	index := lipgloss.NewStyle().Foreground(colorMuted).Render(fmt.Sprintf(stepFormat, step, total))
	name := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true).Render(title)
	return index + rowGap + name
}

// SectionTitle 渲染面板节标题，如 "◆ Server"
func SectionTitle(name string) string {
	return lipgloss.NewStyle().Foreground(colorPrimary).Render(clientUIIconSection + rowGap + name)
}

// checkRow 渲染一行检查结果：状态图标 + 标签 + 可选 muted 详情
func checkRow(icon string, color lipgloss.TerminalColor, label, detail string) string {
	row := lipgloss.NewStyle().Foreground(color).Render(icon) + rowGap + label
	if detail != noDetail {
		row += lipgloss.NewStyle().Foreground(colorMuted).Render(rowDetailPrefix + detail)
	}
	return row
}

// CheckRowOK 渲染成功检查行
func CheckRowOK(label, detail string) string {
	return checkRow(clientUIIconOK, colorSuccess, label, detail)
}

// CheckRowFail 渲染失败检查行
func CheckRowFail(label, detail string) string {
	return checkRow(clientUIIconFail, colorError, label, detail)
}

// CheckRowWarn 渲染警告检查行
func CheckRowWarn(label, detail string) string {
	return checkRow(clientUIIconWarn, colorWarning, label, detail)
}

// SummaryPanel 渲染带圆角边框的总结面板
func SummaryPanel(lines ...string) string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorSuccess).
		Padding(panelVerticalPadding, panelHorizontalPadding).
		Render(strings.Join(lines, lineBreak))
}

// Reachable 统一向导和状态面板中的延迟展示。
func Reachable(latency time.Duration) string {
	return fmt.Sprintf(i18n.Text(constant.ArisClientReachableFormat, reachableZH), latency.Round(time.Millisecond))
}

// ServerOrigin 仅供终端显示，避免把 URL 中的凭据、路径或查询参数写进诊断。
func ServerOrigin(host string) string {
	parsed, err := url.Parse(host)
	if err != nil || parsed.Host == noHost {
		return i18n.Text(serverEN, serverZH)
	}
	origin := url.URL{Scheme: parsed.Scheme, Host: parsed.Host}
	return origin.String()
}
