package pi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"golang.org/x/sys/unix"
)

func closeRead(file *os.File) {
	_ = file.Close() //nolint:errcheck // 文件和目录仅供只读访问，无需刷写。
}

func unlock(file *os.File) {
	_ = unix.Flock(int(file.Fd()), unix.LOCK_UN) //nolint:errcheck // 随即关闭描述符兜底。
}

func owned(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && (info.IsDir() || stat.Nlink == singleLink)
}

func (a *adapter) accepts(path string) bool {
	rel, err := filepath.Rel(a.root, path)
	return filepath.IsAbs(a.root) && a.root != filesystemRoot && err == nil && filepath.IsLocal(rel) &&
		path == filepath.Clean(path) && filepath.Ext(path) == jsonl
}

// 从会话根的父目录开始逐层打开。归档目录必须是私有目录，禁止沿任一级符号链接写入。
func (a *adapter) folder(path string, archive bool) (*os.File, error) {
	if !a.accepts(path) {
		return nil, native.ErrTargetChanged
	}
	parent := filepath.Dir(a.root)
	if physical, err := filepath.EvalSymlinks(parent); err != nil || physical != parent {
		return nil, native.ErrTargetChanged
	}
	dir, err := os.Open(parent) //nolint:gosec // 已核对本机固定根目录的规范路径。
	if err != nil {
		return nil, native.ErrNative
	}
	rel, err := filepath.Rel(parent, filepath.Dir(path))
	if err != nil {
		closeRead(dir)
		return nil, native.ErrTargetChanged
	}
	for i, name := range strings.Split(rel, string(filepath.Separator)) {
		if archive && i == archiveRootIndex {
			name += archiveSuffix
		}
		next, err := childDirectory(dir, name, archive)
		closeRead(dir)
		if err != nil {
			return nil, err
		}
		dir = next
	}
	return dir, nil
}

func childDirectory(dir *os.File, name string, private bool) (*os.File, error) {
	if private {
		err := unix.Mkdirat(int(dir.Fd()), name, archiveDirMode)
		if err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, native.ErrNative
		}
	}
	fd, err := unix.Openat(
		int(dir.Fd()),
		name,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC,
		ignoredMode,
	)
	if err != nil {
		return nil, native.ErrNative
	}
	child := os.NewFile(uintptr(fd), name)
	info, err := child.Stat()
	if err != nil || !owned(info) || private && info.Mode().Perm() != archiveDirMode {
		closeRead(child)
		return nil, native.ErrTargetChanged
	}
	return child, nil
}

func (a *adapter) open(path string) (*os.File, error) {
	dir, err := a.folder(path, false)
	if err != nil {
		return nil, err
	}
	defer closeRead(dir)
	fd, err := unix.Openat(
		int(dir.Fd()),
		filepath.Base(path),
		unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC,
		ignoredMode,
	)
	if err != nil {
		return nil, native.ErrNative
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !owned(info) {
		closeRead(file)
		return nil, native.ErrTargetChanged
	}
	return file, nil
}

func lock(file *os.File) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return native.ErrBusy
		}
		return native.ErrUnsupported
	}
	return nil
}

// 仅在没有自有 Pi 进程时调用，持有原件的排他锁直至原子移动完成。
func (a *adapter) archive(ctx context.Context, target native.Target, in wire.TaskInput) error {
	from, err := a.folder(target.File, false)
	if err != nil {
		return err
	}
	defer closeRead(from)
	to, err := a.folder(target.File, true)
	if err != nil {
		return err
	}
	defer closeRead(to)
	if err := target.Check(in); err != nil {
		return err
	}
	name := filepath.Base(target.File)
	var source, dest unix.Stat_t
	if unix.Fstatat(int(from.Fd()), name, &source, unix.AT_SYMLINK_NOFOLLOW) != nil || unix.Fstat(int(to.Fd()), &dest) != nil {
		return native.ErrTargetChanged
	}
	before, ok := target.FileInfo.Sys().(*syscall.Stat_t)
	if !ok || source.Dev != before.Dev || source.Ino != before.Ino ||
		source.Uid != before.Uid || source.Nlink != singleLink {
		return native.ErrTargetChanged
	}
	if source.Dev != dest.Dev {
		return native.ErrUnsupported
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := moveExclusive(int(from.Fd()), int(to.Fd()), name); err != nil {
		if errors.Is(err, unix.EXDEV) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS) {
			return native.ErrUnsupported
		}
		return native.ErrNative
	}
	return nil
}
