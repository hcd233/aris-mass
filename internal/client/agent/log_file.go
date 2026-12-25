package agent

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"

	"github.com/bytedance/sonic"
	"golang.org/x/sys/unix"
)

type logNode struct {
	file *os.File
	info os.FileInfo
}

func (n logNode) close() {
	if n.file != nil {
		closeFile(n.file)
	}
}

// 每一级相对已核实的目录打开；读路径和轮转检查均不创建文件，也不跟随链接。
func openLogNode(dir int, name string, flags int) (logNode, error) {
	fd, err := unix.Openat(
		dir,
		name,
		flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOCTTY,
		privateFileMode,
	)
	if errors.Is(err, os.ErrNotExist) && flags&unix.O_CREAT == logNoBits {
		return logNode{}, nil
	}
	if err != nil {
		return logNode{}, ErrLogAccess
	}
	f := os.NewFile(uintptr(fd), name)
	info, err := f.Stat()
	if err != nil || !ownerMatches(info) || !logModeOK(name, info) {
		closeFile(f)
		return logNode{}, ErrLogAccess
	}
	return logNode{file: f, info: info}, nil
}

func logModeOK(name string, info os.FileInfo) bool {
	switch name {
	case agentDirName:
		return info.Mode() == os.ModeDir|privateDirMode
	case logFileName, logBackupName, daemonLockName:
		return info.Mode() == privateFileMode
	default:
		// 配置根目录沿用 openAgentDir 的规则，不改变已有目录的权限。
		return filepath.IsAbs(name) && info.IsDir() && info.Mode()&groupOrOtherWrite == logNoBits
	}
}

func openLogDir(root string) (logNode, error) {
	if !filepath.IsAbs(root) {
		return logNode{}, ErrLogAccess
	}
	parent, err := openLogNode(unix.AT_FDCWD, filepath.Clean(root), unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil || parent.file == nil {
		return logNode{}, err
	}
	defer parent.close()
	return openLogNode(int(parent.file.Fd()), agentDirName, unix.O_RDONLY|unix.O_DIRECTORY)
}

func sameLogNode(dir int, name string, expected os.FileInfo) bool {
	node, err := openLogNode(dir, name, unix.O_RDONLY)
	if err != nil {
		return false
	}
	defer node.close()
	if expected == nil {
		return node.info == nil
	}
	return node.info != nil && os.SameFile(node.info, expected)
}

// 复制同一个打开文件描述；即使调用方超时后关闭原句柄，在途写入结束前 flock 仍有效。
func duplicateLogLock(lock *os.File) *os.File {
	if lock == nil {
		return nil
	}
	conn, err := lock.SyscallConn()
	if err != nil {
		return nil
	}
	var held *os.File
	err = conn.Control(func(fd uintptr) {
		dup, err := unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, logMinDupFD)
		if err == nil {
			held = os.NewFile(uintptr(dup), lock.Name())
		}
	})
	if err != nil {
		return nil
	}
	return held
}

// 停止标志不撤销写退出事件的资格。先用独立句柄确认已有独占锁，再核对持锁者就是原句柄。
func logLockHeld(dir int, lock *os.File, boot string) bool {
	if boot == logEmpty || lockBoot(lock) != boot {
		return false
	}
	probe, err := openLogNode(dir, daemonLockName, unix.O_RDONLY)
	if err != nil || probe.file == nil {
		return false
	}
	defer probe.close()
	heldFile, err := lock.Stat()
	if err != nil || !os.SameFile(heldFile, probe.info) {
		return false
	}
	err = unix.Flock(int(probe.file.Fd()), unix.LOCK_SH|unix.LOCK_NB)
	if !errors.Is(err, unix.EWOULDBLOCK) {
		return false
	}
	conn, err := lock.SyscallConn()
	if err != nil {
		return false
	}
	var held bool
	err = conn.Control(func(fd uintptr) { held = unix.Flock(int(fd), unix.LOCK_EX|unix.LOCK_NB) == nil })
	return err == nil && held
}

func appendLogEntry(lock *os.File, boot string, entry LogEntry) error {
	root := filepath.Dir(filepath.Dir(lock.Name()))
	if lock.Name() != filepath.Join(root, agentDirName, daemonLockName) {
		return ErrLogAccess
	}
	dir, err := openLogDir(root)
	if err != nil || dir.file == nil {
		return ErrLogAccess
	}
	defer dir.close()
	fd := int(dir.file.Fd())
	if !logLockHeld(fd, lock, boot) {
		return ErrLogAccess
	}
	data, err := sonic.Marshal(entry)
	if err != nil {
		return ErrLogAccess
	}
	backup, err := openLogNode(fd, logBackupName, unix.O_RDONLY)
	if err != nil {
		return err
	}
	defer backup.close()
	current, err := openLogNode(fd, logFileName, unix.O_CREAT|unix.O_RDWR|unix.O_APPEND)
	if err != nil {
		return err
	}
	data = append(data, logNewline)
	if err := current.appendOrRotate(fd, backup.info, data); err != nil {
		current.close()
		return err
	}
	return current.file.Close()
}

func (n logNode) appendOrRotate(dir int, backup os.FileInfo, line []byte) error {
	size := n.info.Size()
	data := line
	if size > logStartOffset {
		var last [logLastByte]byte
		if _, err := n.file.ReadAt(last[:], size-logLastByte); err != nil {
			return err
		}
		// 非正常退出可能留下半条 JSON；不能让它吞掉下一次启动的首条事件。
		if last[logStartOffset] != logNewline {
			data = append([]byte{logNewline}, line...)
		}
	}
	if !sameLogNode(dir, logFileName, n.info) {
		return ErrLogAccess
	}
	if size <= logMaxBytes-int64(len(data)) {
		_, err := n.file.Write(data)
		return err
	}
	if !sameLogNode(dir, logBackupName, backup) {
		return ErrLogAccess
	}
	if err := unix.Renameat(
		dir,
		logFileName,
		dir,
		logBackupName,
	); err != nil {
		return err
	}
	if !sameLogNode(dir, logBackupName, n.info) {
		return ErrLogAccess
	}
	fresh, err := openLogNode(dir, logFileName, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_APPEND)
	if err != nil {
		return err
	}
	_, err = fresh.file.Write(line)
	return cmp.Or(err, fresh.file.Close())
}
