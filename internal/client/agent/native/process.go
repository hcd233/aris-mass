package native

import (
	"context"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

var (
	ErrNative           = ierr.New(ierr.ErrInternal, enum.AgentReasonNativeError)
	ErrApprovalRequired = ierr.New(ierr.ErrNoPermission, enum.AgentReasonApprovalRequired)
)

// Start 仅接收本地解析的程序、工作目录和适配器固定参数。stderr 由 exec 丢弃。
func Start(ctx context.Context, binary, cwd string, args []string) (cmd *exec.Cmd, stdin io.WriteCloser, stdout io.ReadCloser, err error) {
	if !filepath.IsAbs(binary) || !filepath.IsAbs(cwd) {
		return nil, nil, nil, ErrTargetChanged
	}
	cmd = exec.CommandContext(ctx, binary, args...) //nolint:gosec // 绝对路径由本地可信 PATH 解析，适配器不接受远端命令参数。
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	stdin, err = cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, ErrNative
	}
	stdout, err = cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close() //nolint:errcheck // 创建第二条管道失败，保留启动错误。
		return nil, nil, nil, ErrNative
	}
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return nil, nil, nil, ctx.Err()
		}
		return nil, nil, nil, ErrNative
	}
	return cmd, stdin, stdout, nil
}

// Close 在 Wait 释放组长 PID 之前终止自有组，避免孙进程持有管道或任务继续执行。
func Close(cmd *exec.Cmd, stdin io.WriteCloser, stdout io.ReadCloser) {
	_ = stdin.Close()  //nolint:errcheck // 进程可能已退出。
	_ = cmd.Cancel()   //nolint:errcheck // 上下文取消和正常结束共用一次进程组回收。
	_ = stdout.Close() //nolint:errcheck // 关闭阻塞读取。
	_ = cmd.Wait()     //nolint:errcheck // 协议结果已确认，强制清理产生的退出状态不改变结果。
}
