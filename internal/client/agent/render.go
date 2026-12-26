package agent

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

// Renderer 的零值适合管道：不着色，也不折断路径或日志行。
type Renderer struct {
	Width int
	Color bool
}

func NewRenderer(out io.Writer) Renderer {
	file, ok := out.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return Renderer{}
	}
	width, _, err := term.GetSize(int(file.Fd()))
	if err != nil {
		width = noWidth
	}
	return Renderer{Width: width, Color: true}
}

func (r Renderer) tone(value string, style func(string) string) string {
	if !r.Color {
		return value
	}
	return style(value)
}

func (r Renderer) lines(lines ...string) string {
	if r.Width > noWidth {
		for i, line := range lines {
			if lipgloss.Width(line) > r.Width {
				lines[i] = ansi.Wrap(line, r.Width, emptyField)
			}
		}
	}
	return strings.Join(lines, lineBreak)
}

// 状态来自本机文件；路径、主机名和版本只清理展示副本。
func plain(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return dropControl
		}
		return r
	}, ansi.Strip(value))
}

// Notice 在后台启动前显示已经过校验的连接地址和本机授权范围。
func (r Renderer) Notice(origin string) string {
	return r.lines(
		r.tone(panelName, ui.Prompt)+separator+i18n.Text(startingEN, startingZH),
		emptyField,
		r.tone(i18n.Text(configStageEN, configStageZH), ui.Prompt),
		r.columns(noNumericColumns, [][]string{
			{i18n.Text(noticeTargetEN, noticeTargetZH), plain(origin)},
			{i18n.Text(modeEN, modeZH), i18n.Text(backgroundEN, backgroundZH)},
			{i18n.Text(stopActionEN, stopActionZH), stopHint},
		}),
		emptyField,
		r.tone(i18n.Text(accessEN, accessZH), ui.Prompt),
		r.columns(noNumericColumns, [][]string{
			{i18n.Text(accountEN, accountZH), i18n.Text(noticeAccessEN, noticeAccessZH)},
			{i18n.Text(operationsEN, operationsZH), i18n.Text(noticeActionsEN, noticeActionsZH)},
			{i18n.Text(onlineEN, onlineZH), i18n.Text(noticeContentEN, noticeContentZH)},
			{i18n.Text(retentionEN, retentionZH), i18n.Text(noticeReplayEN, noticeReplayZH)},
			{i18n.Text(permissionsEN, permissionsZH), r.tone(i18n.Text(noticePermissionsEN, noticePermissionsZH), ui.Warning)},
		}),
		emptyField,
		r.tone(i18n.Text(connectStageEN, connectStageZH), ui.Prompt),
		emptyField,
	)
}

// StartFailure 只展示 CLI 已脱敏的错误摘要。
func (r Renderer) StartFailure(message string) string {
	// 系统服务和后台子进程复用 start，退出错误可能发生在注册成功之后。
	if os.Getenv(foregroundEnv) == foregroundEnabled || os.Getenv(daemonEnv) == childEnabled {
		return message
	}
	return r.lines(
		r.tone(panelName, ui.Prompt)+separator+r.tone(i18n.Text(startFailedEN, startFailedZH), ui.Warning),
		gap+plain(message),
		emptyField,
		r.action(i18n.Text(statusActionEN, statusActionZH), statusHint),
		r.logsHint(true),
	)
}

func (r Renderer) Start(s Status) string {
	if s.StartPending {
		return r.lines(i18n.Text(servicePendingEN, servicePendingZH))
	}
	if s.RestartPending {
		return r.lines(i18n.Text(restartPendingEN, restartPendingZH), r.action(i18n.Text(statusActionEN, statusActionZH), statusHint))
	}
	if s.BootID == emptyField || s.PID == pendingPID {
		return r.Status(s)
	}
	if s.Restarted {
		return r.lines(r.tone(i18n.Text(restartedEN, restartedZH), ui.Success), r.Status(s))
	}
	if s.Host == emptyField {
		return r.lines(i18n.Text(existingEN, existingZH), r.Status(s))
	}
	if !s.Connected {
		return r.Status(s)
	}
	tools := []string{}
	if s.Codex.Status != enum.AgentStatusMissing {
		tools = append(tools, codexName)
	}
	if s.Pi.Status != enum.AgentStatusMissing {
		tools = append(tools, piName)
	}
	summary := i18n.Text(noToolsEN, noToolsZH)
	if len(tools) != emptyList {
		names := strings.Join(tools, i18n.Text(listSeparatorEN, listSeparatorZH))
		summary = fmt.Sprintf(i18n.Text(syncingToolsEN, syncingToolsZH), names)
	}
	connected := r.tone(i18n.Text(connectedEN, connectedZH), ui.Success)
	lines := []string{
		r.tone(panelName, ui.Prompt) + separator + connected,
		r.columns(noNumericColumns, [][]string{
			{i18n.Text(deviceEN, deviceZH), plain(s.Name)},
			{pidLabel, fmt.Sprintf(pidFormat, s.PID, plain(s.Version))},
			{i18n.Text(toolsEN, toolsZH), summary},
		}),
	}
	if s.LogFailed {
		lines = append(lines, r.tone(i18n.Text(logNoticeEN, logNoticeZH), ui.Warning))
	}
	return r.lines(append(lines, emptyField, r.action(i18n.Text(statusActionEN, statusActionZH), statusHint))...)
}

func (r Renderer) Stop(stopped bool) string {
	result := i18n.Text(notRunningEN, notRunningZH)
	if stopped {
		result = panelName + separator + r.tone(i18n.Text(stoppedEN, stoppedZH), ui.Success)
	}
	return r.lines(result, r.action(i18n.Text(startActionEN, startActionZH), startHint))
}

func (r Renderer) Status(s Status) string {
	title := r.tone(panelName, ui.Prompt)
	switch {
	case s.BootID == emptyField:
		return r.lines(
			title+separator+i18n.Text(stoppedEN, stoppedZH),
			r.action(i18n.Text(startActionEN, startActionZH), startHint),
			r.logsHint(false),
		)
	case s.PID == pendingPID:
		return r.lines(title+separator+i18n.Text(registeringEN, registeringZH), r.logsHint(false))
	}
	link := r.tone(i18n.Text(reconnectingEN, reconnectingZH), ui.Warning)
	if s.Connected {
		link = r.tone(i18n.Text(connectedEN, connectedZH), ui.Success)
	}
	header := title + separator + i18n.Text(runningEN, runningZH)
	if r.narrow() {
		header += lineBreak + link
	} else {
		header += separator + link
	}
	lines := []string{
		header, emptyField,
		r.tone(i18n.Text(connectionEN, connectionZH), ui.Prompt), r.connection(s),
		emptyField, r.tone(i18n.Text(toolsEN, toolsZH), ui.Prompt), r.tools(s),
	}
	if s.RestartPending {
		lines = append(lines, emptyField, r.tone(i18n.Text(restartPendingEN, restartPendingZH), ui.Hint))
	}
	warnings := statusWarnings(s)
	if len(warnings) > emptyList {
		lines = append(lines, emptyField)
		for _, warning := range warnings {
			lines = append(lines, r.tone(warning, ui.Warning))
		}
	}
	issue := !s.Connected || len(warnings) > emptyList || toolWarning(s.Codex) || toolWarning(s.Pi)
	return r.lines(append(lines, emptyField, r.logsHint(issue))...)
}

func (r Renderer) narrow() bool { return r.Width > noWidth && r.Width < wideStatus }

func (r Renderer) logsHint(issue bool) string {
	cmd := logsHint
	if issue && (r.Width == noWidth || r.Width >= lipgloss.Width(warningsHint)) {
		cmd = warningsHint
	}
	return r.action(i18n.Text(viewLogsEN, viewLogsZH), cmd)
}

func (r Renderer) action(label, cmd string) string {
	join := gap
	if r.Width > noWidth && lipgloss.Width(label+gap+cmd) > r.Width {
		join = lineBreak
	}
	return r.tone(label, ui.Hint) + join + cmd
}

func reportTime(value time.Time) string {
	if value.IsZero() {
		return i18n.Text(notReportedEN, notReportedZH)
	}
	return value.Local().Format(time.TimeOnly)
}

func (r Renderer) connection(s Status) string {
	pid := fmt.Sprintf(pidFormat, s.PID, plain(s.Version))
	active, heartbeat := i18n.Text(activeEN, activeZH), i18n.Text(heartbeatEN, heartbeatZH)
	synced, cwd := i18n.Text(syncEN, syncZH), i18n.Text(directoryEN, directoryZH)
	if r.narrow() {
		return r.columns(noNumericColumns, [][]string{
			{pidLabel, pid}, {heartbeat, reportTime(s.LastHeartbeat)}, {active, strconv.Itoa(s.Active)},
			{synced, reportTime(s.LastSync)}, {cwd, plain(s.CWD)},
		})
	}
	return r.columns(noNumericColumns, [][]string{
		{pidLabel, pid, active, strconv.Itoa(s.Active)},
		{heartbeat, reportTime(s.LastHeartbeat), synced, reportTime(s.LastSync)},
		{cwd, plain(s.CWD)},
	})
}

func (r Renderer) toolState(tool ToolStatus) string {
	switch tool.Status {
	case enum.AgentStatusReady:
		return r.tone(i18n.Text(readyEN, readyZH), ui.Success)
	case enum.AgentStatusMissing:
		return r.tone(i18n.Text(missingEN, missingZH), ui.Warning)
	case enum.AgentStatusDegraded:
		return r.tone(i18n.Text(degradedEN, degradedZH), ui.Warning)
	default:
		return i18n.Text(syncingEN, syncingZH)
	}
}

func (r Renderer) tools(s Status) string {
	status := i18n.Text(stateEN, stateZH)
	dirs := i18n.Text(workspacesEN, workspacesZH)
	sessions := i18n.Text(sessionsEN, sessionsZH)
	skipped := i18n.Text(skippedEN, skippedZH)
	if r.narrow() {
		block := func(name string, tool ToolStatus) string {
			return r.tone(name, ui.Prompt) + lineBreak + r.columns(noNumericColumns, [][]string{
				{status, r.toolState(tool)}, {dirs, strconv.Itoa(tool.Workspaces)},
				{sessions, strconv.Itoa(tool.Sessions)}, {skipped, strconv.Itoa(tool.Skipped)},
			})
		}
		return r.lines(block(codexName, s.Codex), emptyField, block(piName, s.Pi))
	}
	row := func(name string, tool ToolStatus) []string {
		return []string{
			name, r.toolState(tool),
			strconv.Itoa(tool.Workspaces), strconv.Itoa(tool.Sessions), strconv.Itoa(tool.Skipped),
		}
	}
	return r.columns(firstToolCount, [][]string{
		{i18n.Text(nameEN, nameZH), status, dirs, sessions, skipped},
		row(codexName, s.Codex), row(piName, s.Pi),
	})
}

// 文本左对齐，计数右对齐；启动目录这样的行末自由文本不撑开前面的列。
func (r Renderer) columns(numericFrom int, rows [][]string) string {
	widths := make([]int, len(rows[firstIndex]))
	for _, row := range rows {
		for col, value := range row {
			if col >= numericFrom || col < len(row)-lastColumnOffset {
				widths[col] = max(widths[col], lipgloss.Width(value))
			}
		}
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		for col, value := range row {
			padding := strings.Repeat(space, max(noWidth, widths[col]-lipgloss.Width(value)))
			if col >= numericFrom {
				row[col] = padding + value
			} else if col < len(row)-lastColumnOffset {
				row[col] = value + padding
			}
		}
		lines[i] = gap + strings.Join(row, gap)
		if len(row) == pairColumns && r.Width > len(gap+gap) && lipgloss.Width(lines[i]) > r.Width {
			// 长值单独成行，保持续行缩进，并优先在单词边界折行。
			indent := gap + gap
			value := ansi.Wrap(row[len(row)-lastColumnOffset], r.Width-len(indent), emptyField)
			lines[i] = gap + strings.TrimRight(row[firstIndex], space) + lineBreak + indent +
				strings.ReplaceAll(value, lineBreak, lineBreak+indent)
		}
	}
	return strings.Join(lines, lineBreak)
}

func toolWarning(tool ToolStatus) bool {
	return tool.Status == enum.AgentStatusMissing || tool.Status == enum.AgentStatusDegraded
}

func statusWarnings(s Status) []string {
	warnings := []string{}
	if s.Codex.Skipped > noSkipped {
		warnings = append(warnings, fmt.Sprintf(i18n.Text(skippedNoticeEN, skippedNoticeZH), codexName, s.Codex.Skipped))
	}
	if s.Pi.Skipped > noSkipped {
		warnings = append(warnings, fmt.Sprintf(i18n.Text(skippedNoticeEN, skippedNoticeZH), piName, s.Pi.Skipped))
	}
	if s.SyncFailed {
		warnings = append(warnings, i18n.Text(syncNoticeEN, syncNoticeZH))
	}
	if s.LogFailed {
		warnings = append(warnings, i18n.Text(logNoticeEN, logNoticeZH))
	}
	if s.LastIssue != emptyField {
		warnings = append(warnings, fmt.Sprintf(i18n.Text(taskNoticeEN, taskNoticeZH), reasonText(s.LastIssue)))
	}
	return warnings
}

func reasonText(reason string) string {
	switch reason {
	case enum.AgentLogReasonAuth:
		return i18n.Text(reasonAuthEN, reasonAuthZH)
	case enum.AgentLogReasonNetwork:
		return i18n.Text(reasonNetworkEN, reasonNetworkZH)
	case enum.AgentLogReasonRejected:
		return i18n.Text(reasonRejectedEN, reasonRejectedZH)
	case enum.AgentLogReasonLocal:
		return i18n.Text(reasonLocalEN, reasonLocalZH)
	case enum.AgentReasonQueueTimeout:
		return i18n.Text(reasonQueueEN, reasonQueueZH)
	case enum.AgentReasonInterrupted:
		return i18n.Text(reasonInterruptedEN, reasonInterruptedZH)
	case enum.AgentReasonTargetChanged:
		return i18n.Text(reasonTargetEN, reasonTargetZH)
	case enum.AgentReasonBusy:
		return i18n.Text(reasonBusyEN, reasonBusyZH)
	case enum.AgentReasonUnsupported:
		return i18n.Text(reasonUnsupportedEN, reasonUnsupportedZH)
	case enum.AgentReasonApprovalRequired:
		return i18n.Text(reasonApprovalEN, reasonApprovalZH)
	case enum.AgentReasonNativeError:
		return i18n.Text(reasonNativeEN, reasonNativeZH)
	case enum.AgentReasonOutputLimit:
		return i18n.Text(reasonLimitEN, reasonLimitZH)
	case enum.AgentReasonHistoryChanged:
		return i18n.Text(reasonHistoryEN, reasonHistoryZH)
	default:
		return i18n.Text(unknownReasonEN, unknownReasonZH)
	}
}
