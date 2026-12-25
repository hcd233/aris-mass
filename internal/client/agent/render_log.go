package agent

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/client/ui"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

// Log 只使用白名单字段，按查看时的语言和本地时间显示事件。
func (r Renderer) Log(e LogEntry) string {
	if !e.valid() {
		return emptyField
	}
	level := i18n.Text(infoEN, infoZH)
	switch e.Level {
	case enum.AgentLogWarn:
		level = r.tone(i18n.Text(warnEN, warnZH), ui.Warning)
	case enum.AgentLogError:
		level = r.tone(i18n.Text(errorEN, errorZH), ui.Warning)
	default:
		level = r.tone(level, ui.Hint)
	}
	group, message := eventText(e)
	if e.Tool != emptyField {
		name := codexName
		if e.Tool == enum.AgentHarnessPi {
			name = piName
		}
		message = name + separator + message
	}
	if e.Reason != emptyField {
		message += separator + reasonText(e.Reason)
	}
	level += strings.Repeat(space, max(noWidth, lipgloss.Width(i18n.Text(warnEN, warnZH))-lipgloss.Width(level)))
	group += strings.Repeat(space, max(noWidth, lipgloss.Width(i18n.Text(connectionEN, connectionZH))-lipgloss.Width(group)))
	return r.lines(strings.Join([]string{reportTime(e.Time), level, group, message}, gap))
}

func eventText(e LogEntry) (group, message string) {
	switch e.Event {
	case enum.AgentLogStarted:
		return i18n.Text(processEN, processZH), i18n.Text(startedEN, startedZH)
	case enum.AgentLogRegistered:
		return i18n.Text(connectionEN, connectionZH), i18n.Text(registeredEN, registeredZH)
	case enum.AgentLogRegistrationFailed:
		return i18n.Text(connectionEN, connectionZH), i18n.Text(registrationFailedEN, registrationFailedZH)
	case enum.AgentLogDisconnected:
		return i18n.Text(connectionEN, connectionZH), i18n.Text(disconnectedEN, disconnectedZH)
	case enum.AgentLogReconnected:
		return i18n.Text(connectionEN, connectionZH), i18n.Text(reconnectedEN, reconnectedZH)
	case enum.AgentLogToolReady, enum.AgentLogToolDegraded:
		state := i18n.Text(readyEN, readyZH)
		if e.Event == enum.AgentLogToolDegraded {
			state = i18n.Text(degradedEN, degradedZH)
			// 扫描中断时守护进程只记录跳过数，不把未测量的目录和会话显示成零。
			if e.Workspaces == logNoCount && e.Sessions == logNoCount {
				counts := fmt.Sprintf(i18n.Text(skippedCountEN, skippedCountZH), e.Skipped)
				return i18n.Text(toolEN, toolZH), state + separator + counts
			}
		}
		counts := fmt.Sprintf(i18n.Text(countsEN, countsZH), e.Workspaces, e.Sessions, e.Skipped)
		return i18n.Text(toolEN, toolZH), state + separator + counts
	case enum.AgentLogToolMissing:
		return i18n.Text(toolEN, toolZH), i18n.Text(missingEN, missingZH)
	case enum.AgentLogSyncFailed:
		return i18n.Text(inventoryEN, inventoryZH), i18n.Text(syncFailedEN, syncFailedZH)
	case enum.AgentLogSyncRecovered:
		return i18n.Text(inventoryEN, inventoryZH), i18n.Text(syncRecoveredEN, syncRecoveredZH)
	case enum.AgentLogTaskStarted:
		return i18n.Text(taskEN, taskZH), i18n.Text(taskStartedEN, taskStartedZH)
	case enum.AgentLogTaskSucceeded:
		return i18n.Text(taskEN, taskZH), i18n.Text(taskSucceededEN, taskSucceededZH)
	case enum.AgentLogTaskFailed:
		return i18n.Text(taskEN, taskZH), i18n.Text(taskFailedEN, taskFailedZH)
	case enum.AgentLogConfigChanged:
		return i18n.Text(processEN, processZH), i18n.Text(changedEN, changedZH)
	case enum.AgentLogStopped:
		return i18n.Text(processEN, processZH), i18n.Text(stoppedEN, stoppedZH)
	default:
		return emptyField, emptyField
	}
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
