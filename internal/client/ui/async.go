package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// RunWithSpinner 显示 spinner 执行 action；out 非 TTY 时静默执行（自动降级）。
//
// Ctrl-C 会取消 action 的 ctx 并等待它退出；action panic 会转成错误。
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
	done := make(chan error, 1)
	go func() {
		lastPercent := clientUIProgressUnknown
		report := func(received, total int64) {
			if total <= 0 {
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
		return ierr.Wrap(ierr.ErrInternal, err, "run spinner program")
	}
	if !finalModel.(*spinModel).isDone {
		return ierr.New(ierr.ErrValidation, "aborted by user")
	}
	return actionErr
}

// runAction 执行 action 并把 panic 转成错误
func runAction(ctx context.Context, action func(context.Context) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = ierr.Newf(ierr.ErrInternal, "action panicked: %v", recovered)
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
		return m.spinner.View() + " " + title
	}
	filled := m.percent * clientUIProgressWidth / clientUIProgressFull
	bar := strings.Repeat("=", filled) + strings.Repeat("-", clientUIProgressWidth-filled)
	return fmt.Sprintf("[%s] %3d%% %s", bar, m.percent, title)
}

func isTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}
