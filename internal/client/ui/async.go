package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// RunWithSpinner 显示 spinner 执行 action；out 非 TTY 时静默执行（自动降级）。
//
// Ctrl-C 取消传给 action 的 ctx，并等待操作结束后报告中止。仅用于可取消操作，
// 不可逆写盘使用 RunCommit，以免写成后仍报告 aborted。action panic 会转成错误。
func RunWithSpinner(ctx context.Context, in io.Reader, out io.Writer, title string, action func(context.Context) error) error {
	return RunWithProgress(
		ctx,
		in,
		out,
		title,
		func(ctx context.Context, _ func(int64, int64)) error { return action(ctx) },
	)
}

// RunWithProgress 改用字节数进度条；action 可同步调用 report，非 TTY 时 report 为 nil。
func RunWithProgress(
	ctx context.Context,
	in io.Reader,
	out io.Writer,
	title string,
	action func(context.Context, func(received, total int64)) error,
) error {
	if !isTerminal(out) {
		return runAction(ctx, func(ctx context.Context) error { return action(ctx, nil) })
	}
	actionCtx, cancel := context.WithCancel(ctx)

	model := &spinModel{
		spinner: spinner.New(spinner.WithSpinner(spinner.Dot)),
		title:   title,
		percent: clientUIProgressUnknown,
	}
	program := tea.NewProgram(model, tea.WithInput(in), tea.WithOutput(out))
	done := make(chan error, completionBufferSize)
	go func() {
		lastPercent := clientUIProgressUnknown
		report := func(received, total int64) {
			if total <= unknownTotal {
				return
			}
			percent := int(float64(min(received, total)) * clientUIProgressFull / float64(total))
			if percent != lastPercent {
				lastPercent = percent
				program.Send(actionProgressMsg{percent: percent})
			}
		}
		err := runAction(actionCtx, func(ctx context.Context) error { return action(ctx, report) })
		done <- err
		program.Send(actionDoneMsg{})
	}()

	finalModel, err := program.Run()
	cancel()
	actionErr := <-done
	if err != nil {
		return ierr.New(ierr.ErrInternal, i18n.Text(renderFailureEN, renderFailureZH))
	}
	if !finalModel.(*spinModel).isDone {
		return ierr.New(ierr.ErrValidation, i18n.Text(abortedEN, abortedZH))
	}
	return actionErr
}

// RunCommit 在提交前接受取消；开始后同步等待写入，并只返回真实提交结果。
func RunCommit(ctx context.Context, commit func() error) error {
	// 提交期间终端不在 raw 模式：Ctrl-C 是 SIGINT，而非 spinner 的按键消息。
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	if err := ctx.Err(); err != nil {
		return err
	}
	return runAction(ctx, func(context.Context) error { return commit() })
}

// runAction 执行 action 并把 panic 转成错误
func runAction(ctx context.Context, action func(context.Context) error) (err error) {
	defer func() {
		if recover() != nil {
			err = ierr.New(ierr.ErrInternal, i18n.Text(actionFailureEN, actionFailureZH))
		}
	}()
	return action(ctx)
}

type actionDoneMsg struct{}

type actionProgressMsg struct{ percent int }

type spinModel struct {
	spinner spinner.Model
	title   string
	percent int
	isDone  bool
}

func (m *spinModel) Init() tea.Cmd {
	return m.spinner.Tick
}

func (m *spinModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case actionDoneMsg:
		m.isDone = true
		return m, tea.Quit
	case actionProgressMsg:
		m.percent = msg.percent
		return m, nil
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
	}
	if m.percent != clientUIProgressUnknown {
		return m, nil
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return m, cmd
}

func (m *spinModel) View() string {
	title := lipgloss.NewStyle().Foreground(colorMuted).Render(m.title)
	if m.percent == clientUIProgressUnknown {
		return m.spinner.View() + rowGap + title
	}
	filled := m.percent * clientUIProgressWidth / clientUIProgressFull
	bar := strings.Repeat(progressFilled, filled) + strings.Repeat(progressRemaining, clientUIProgressWidth-filled)
	return fmt.Sprintf(progressFormat, bar, m.percent, title)
}

func isTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}
