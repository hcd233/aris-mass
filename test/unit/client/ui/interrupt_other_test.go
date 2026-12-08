//go:build !linux

package ui

import "github.com/hcd233/aris-mass/internal/common/ierr"

// canInterruptCurrentThread 非 Linux 平台缺少线程定向信号，无法确定性复现提交中途中断。
const canInterruptCurrentThread = false

// interruptCurrentThread 非 Linux 平台不支持，调用方须先检查 canInterruptCurrentThread。
func interruptCurrentThread() error {
	return ierr.New(ierr.ErrInternal, "thread-directed SIGINT is only supported on Linux")
}
