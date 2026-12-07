//go:build linux

package ui

import (
	"runtime"
	"syscall"
)

// canInterruptCurrentThread 标记当前平台能否同步投递 SIGINT。
//
// kill(getpid()) 是进程定向信号，内核可能把它交给主线程异步处理；若处理晚于
// RunCommit 的 stop()，信号会按默认动作杀死进程，测试偶发失败。tgkill 定向当前线程，
// 信号在系统调用返回用户态前就交给 Go 运行时，处理时刻必然落在 RunCommit 注册期内。
const canInterruptCurrentThread = true

// interruptCurrentThread 向当前 OS 线程同步发送 SIGINT。
func interruptCurrentThread() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return syscall.Tgkill(syscall.Getpid(), syscall.Gettid(), syscall.SIGINT)
}
