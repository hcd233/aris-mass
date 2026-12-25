package ui

import (
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/huh"
	"golang.org/x/term"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// TerminalIO 解析交互终端：stdin 是 TTY 直接用；否则打开 /dev/tty（curl|sh 场景）。
// 都不可用时返回携带 nonInteractiveMessage 的校验错误；cleanup 负责关闭打开的 /dev/tty。
func TerminalIO(in io.Reader, nonInteractiveMessage string) (ttyIn io.Reader, ttyOut io.Writer, cleanup func(), err error) {
	if file, ok := in.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		return in, os.Stdout, func() {}, nil
	}
	tty, openErr := os.OpenFile(constant.ArisClientDevTTYPath, os.O_RDWR, existingTTYMode)
	if openErr != nil {
		return nil, nil, nil, ierr.New(ierr.ErrValidation, nonInteractiveMessage)
	}
	return tty, tty, func() { _ = tty.Close() }, nil //nolint:errcheck // best-effort close
}

// NewForm 构造单字段表单，统一主题、输入输出并隐藏帮助栏
func NewForm(in io.Reader, out io.Writer, field huh.Field) *huh.Form {
	return huh.NewForm(huh.NewGroup(field)).
		WithInput(in).
		WithOutput(out).
		WithTheme(HuhTheme()).
		WithShowHelp(false)
}

// PrintLines 逐行写出（best-effort，终端输出失败不影响命令结果）
func PrintLines(out io.Writer, lines ...string) {
	for _, line := range lines {
		_, _ = fmt.Fprintln(out, line) //nolint:errcheck // best-effort stdout
	}
}
