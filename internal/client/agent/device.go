// Package agent 管理当前用户的本机 Agent。
package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// LoadDevice 在配置根目录下读取设备身份。只有首次启动时创建，损坏时保留原件。
func LoadDevice(root string) ([deviceBytes]byte, error) {
	return loadDevice(context.Background(), root)
}

// loadDevice 让后台启动在等待其他进程初始化设备时也能响应父进程退出。
func loadDevice(ctx context.Context, root string) ([deviceBytes]byte, error) {
	var device [deviceBytes]byte
	dir, err := openAgentDir(root)
	if err != nil {
		return device, err
	}
	defer func() { _ = dir.Close() }() //nolint:errcheck // 只读目录，关闭时释放短期锁
	if err := lockAgentDir(ctx, dir); err != nil {
		return device, err
	}
	path := filepath.Join(dir.Name(), deviceFileName)
	// 禁止跟随链接，若文件被换成 FIFO 也不会在检查类型前阻塞。
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := os.OpenFile(path, flags, ignoredMode) //nolint:gosec // 私有目录下的固定文件名
	if errors.Is(err, os.ErrNotExist) {
		if _, err := rand.Read(device[:]); err != nil {
			return device, ierr.Wrap(ierr.ErrInternal, err, generateDeviceMessage)
		}
		if err := atomicfile.Write(path, device[:], privateFileMode); err != nil {
			return [deviceBytes]byte{}, err
		}
		return device, nil
	}
	if err != nil {
		return device, ierr.Wrap(ierr.ErrInternal, err, openDeviceMessage)
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // 只读文件
	info, err := f.Stat()
	if err != nil {
		return device, ierr.Wrap(ierr.ErrInternal, err, inspectDeviceMessage)
	}
	if !ownerMatches(info) || info.Mode() != privateFileMode || info.Size() != deviceBytes {
		return device, ierr.New(ierr.ErrValidation, invalidDeviceMessage)
	}
	if _, err := io.ReadFull(f, device[:]); err != nil {
		return [deviceBytes]byte{}, ierr.Wrap(ierr.ErrInternal, err, readDeviceMessage)
	}
	return device, nil
}

// lockAgentDir 仅在初始化设备或写状态时短暂持有，等待期间可响应停止请求。
func lockAgentDir(ctx context.Context, dir *os.File) error {
	flags := syscall.LOCK_EX
	if ctx.Done() != nil {
		flags |= syscall.LOCK_NB
	}
	for {
		err := syscall.Flock(int(dir.Fd()), flags)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return ierr.Wrap(ierr.ErrInternal, err, lockDirectoryMessage)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(statusInterval):
		}
	}
}

// openAgentDir 复用现有配置目录，不更改其权限，也不跟随配置根或私有目录的符号链接。
func openAgentDir(root string) (*os.File, error) {
	if !filepath.IsAbs(root) {
		return nil, ierr.New(ierr.ErrValidation, invalidClientDirMessage)
	}
	root = filepath.Clean(root)
	if err := os.Mkdir(root, privateDirMode); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, ierr.Wrap(ierr.ErrInternal, err, createClientDirMessage)
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || !ownerMatches(info) || info.Mode()&groupOrOtherWrite != noPermissions {
		return nil, ierr.New(ierr.ErrValidation, unsafeClientDirMessage)
	}
	path := filepath.Join(root, agentDirName)
	if err := os.Mkdir(path, privateDirMode); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, ierr.Wrap(ierr.ErrInternal, err, createAgentDirMessage)
	}
	dir, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, ignoredMode)
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrInternal, err, openAgentDirMessage)
	}
	info, err = dir.Stat()
	if err != nil || !ownerMatches(info) || info.Mode() != os.ModeDir|privateDirMode {
		_ = dir.Close() //nolint:errcheck // 校验失败，丢弃只读句柄
		return nil, ierr.New(ierr.ErrValidation, unsafeAgentDirMessage)
	}
	return dir, nil
}

func ownerMatches(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return false
	}
	return info.IsDir() || stat.Nlink == singleLink
}
