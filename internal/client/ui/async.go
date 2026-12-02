package ui

import (
	"context"
	"io"
	"os"
	"os/signal"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// RunWithSpinner 显示 spinner 执行 action；out 非 TTY 时静默执行（自动降级）。
//
// Ctrl-C 取消传给 action 的 ctx，并等待操作结束后报告中止。仅用于可取消操作，
// 不可逆写盘使用 RunCommit，以免写成后仍报告 aborted。action panic 会转成错误。
func RunWithSpinner(ctx context.Context, in io.Reader, out io.Writer, title string, action func(context.Context) error) error {
	if !isTerminal(out) {
		return runAction(ctx, action)
	}
	actionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	model := &spinModel{spinner: spinner.New(spinner.WithSpinner(spinner.Dot)), title: title}
	program := tea.NewProgram(model, tea.WithInput(in), tea.WithOutput(out))
	done := make(chan error, 1)
	go func() {
		err := runAction(actionCtx, action)
		done <- err
		program.Send(actionDoneMsg{err: err})
	}()

	finalModel, err := program.Run()
	if err != nil {
		cancel()
		<-done
		return ierr.Wrap(ierr.ErrInternal, err, "run spinner program")
	}
	result := finalModel.(*spinModel)
	if result.aborted {
		cancel()
		<-done
		return ierr.New(ierr.ErrValidation, "aborted by user")
	}
	return result.err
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
		if recovered := recover(); recovered != nil {
			err = ierr.Newf(ierr.ErrInternal, "action panicked: %v", recovered)
		}
	}()
	return action(ctx)
}

type actionDoneMsg struct{ err error }

type spinModel struct {
	spinner spinner.Model
	title   string
	err     error
	aborted bool
}

func (m *spinModel) Init() tea.Cmd {
	return m.spinner.Tick
}

func (m *spinModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case actionDoneMsg:
		m.err = msg.err
		return m, tea.Quit
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			m.aborted = true
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return m, cmd
}

func (m *spinModel) View() string {
	return m.spinner.View() + " " + lipgloss.NewStyle().Foreground(colorMuted).Render(m.title)
}

func isTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}
