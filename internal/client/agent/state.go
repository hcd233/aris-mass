package agent

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/atomicfile"
	"github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Status 只持久化本次启动及同步摘要。BootID 非空表示持锁，PID 为零表示仍在注册。
type Status struct {
	BootID         string     `json:"bootId"`
	ConfigID       string     `json:"configId"`
	GrantID        string     `json:"grantId,omitempty"`
	PID            int        `json:"pid"`
	Version        string     `json:"version"`
	CWD            string     `json:"cwd"`
	Connected      bool       `json:"connected"`
	LastHeartbeat  time.Time  `json:"lastHeartbeat"`
	LastSync       time.Time  `json:"lastSync,omitzero"`
	Active         int        `json:"active"`
	CanRestart     bool       `json:"canRestart,omitzero"`
	RestartPending bool       `json:"restartPending,omitzero"`
	StartPending   bool       `json:"-"`
	Restarted      bool       `json:"-"`
	LastIssue      string     `json:"lastIssue,omitempty"`
	LogFailed      bool       `json:"logFailed,omitzero"`  // 本批次曾丢失事件，后续写入成功也保留。
	SyncFailed     bool       `json:"syncFailed,omitzero"` // 至少一个工具的清单上报尚未恢复。
	Codex          ToolStatus `json:"codex"`
	Pi             ToolStatus `json:"pi"`
	Host           string     `json:"-"`
	Name           string     `json:"-"`
}

type ToolStatus struct {
	Status     string `json:"status"`
	Workspaces int    `json:"workspaces"`
	Sessions   int    `json:"sessions"`
	Skipped    int    `json:"skipped"`
}

func (s Status) save(ctx context.Context, lock *daemonLock) error {
	data, err := sonic.Marshal(s)
	if err != nil {
		return ierr.ErrDTOMarshal
	}
	// 与下一批次的设备初始化互斥，避免旧进程在新进程发布状态后覆盖它。
	if err := lockAgentDir(ctx, lock.dir); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(lock.dir.Fd()), syscall.LOCK_UN) }() //nolint:errcheck // 目录关闭也会释放锁。
	if ctx.Err() != nil || !lock.valid() {
		return context.Canceled
	}
	return atomicfile.Write(filepath.Join(lock.dir.Name(), statusFileName), data, privateFileMode)
}

func closeFile(file *os.File) {
	_ = file.Close() //nolint:errcheck // 只读文件、进程管道和锁，写入结果单独检查。
}

func privateFile(path string, flags int) (*os.File, error) {
	flags |= syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := os.OpenFile(path, flags, privateFileMode) //nolint:gosec // 私有目录内的固定文件名，禁止跟随符号链接。
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || info.Mode() != privateFileMode || !ownerMatches(info) {
		closeFile(f)
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(filePermissionEN, filePermissionZH))
	}
	return f, nil
}

// 锁文件只写当前批次标识。复用同一 inode，持锁期间不能 rename 或删除锁文件。
func lockDaemon(dir *os.File, boot string) (*daemonLock, error) {
	lock, err := privateFile(filepath.Join(dir.Name(), daemonLockName), os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		closeFile(lock)
		return nil, err
	}
	previous := lockBoot(lock)
	if _, err := lock.WriteString(boot); err != nil {
		closeFile(lock)
		return nil, err
	}
	if err := lock.Truncate(int64(len(boot))); err != nil {
		closeFile(lock)
		return nil, err
	}
	return &daemonLock{
		file: lock, dir: dir, boot: boot, marker: filepath.Join(dir.Name(), stopPrefix+boot),
		previous: previous, grant: readAutostart(dir.Name()),
	}, nil
}

type daemonLock struct {
	file     *os.File
	dir      *os.File
	boot     string
	marker   string
	grant    string
	previous string
}

// flock 锁定的是已打开的文件。路径或文件内的批次被替换后，旧进程不再拥有本机控制权。
func lockBoot(lock *os.File) string {
	data, err := io.ReadAll(io.NewSectionReader(lock, fileStart, maxStatusBytes))
	if err != nil || !wire.ValidTaskID(string(data)) {
		return emptyField
	}
	held, err := lock.Stat()
	if err != nil {
		return emptyField
	}
	current, err := os.Lstat(lock.Name())
	if err != nil || !os.SameFile(held, current) || current.Mode() != privateFileMode || !ownerMatches(current) {
		return emptyField
	}
	return string(data)
}

func (l *daemonLock) valid() bool {
	// 即使 stop 读到的是 exec 前的旧 BootID，交接后的新批次也必须响应同一次撤权。
	return lockBoot(l.file) == l.boot && !stopRequested(l.marker) && readAutostart(l.dir.Name()) == l.grant
}

// 信号或认证失败退出时也标记收尾，不能把等待下线的旧批次当作启动成功。
func (l *daemonLock) markStopping() {
	if l.valid() {
		_ = atomicfile.Write(l.marker, nil, privateFileMode) //nolint:errcheck // 尽力通知并发启动，随后释放锁。
	}
}

func (l *daemonLock) watch(ctx context.Context, cancel context.CancelFunc) {
	tick := time.Tick(statusInterval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			if !l.valid() {
				cancel()
				return
			}
		}
	}
}

func activeBoot(root string) (string, error) {
	if _, err := os.Lstat(filepath.Join(root, agentDirName)); errors.Is(err, os.ErrNotExist) {
		return emptyField, nil
	}
	dir, err := openAgentDir(root)
	if err != nil {
		return emptyField, err
	}
	defer closeFile(dir)
	lock, err := privateFile(filepath.Join(dir.Name(), daemonLockName), os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return emptyField, nil
	}
	if err != nil {
		return emptyField, err
	}
	defer closeFile(lock)
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		return emptyField, nil
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		return emptyField, err
	}
	boot := lockBoot(lock)
	if boot == emptyField {
		return emptyField, ierr.New(ierr.ErrValidation, i18n.Text(bootUnknownEN, bootUnknownZH))
	}
	return boot, nil
}

// ReadStatus 只查看本机。未持锁或锁的批次不同，残留状态文件无效。
func ReadStatus(ctx context.Context) (Status, error) {
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	paths, err := config.DefaultPaths()
	if err != nil {
		return Status{}, ierr.New(ierr.ErrInternal, i18n.Text(statusReadEN, statusReadZH))
	}
	boot, err := activeBoot(paths.Root)
	if err != nil {
		return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(statusReadEN, statusReadZH))
	}
	if boot == emptyField {
		return Status{}, nil
	}
	return readBootStatus(paths.Root, boot)
}

func readBootStatus(root, boot string) (Status, error) {
	path := filepath.Join(root, agentDirName, statusFileName)
	file, err := privateFile(path, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return Status{BootID: boot}, nil
	}
	if err != nil {
		return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(statusReadEN, statusReadZH))
	}
	defer closeFile(file)
	raw, err := io.ReadAll(io.LimitReader(file, maxStatusBytes))
	var status Status
	if err != nil || sonic.Unmarshal(raw, &status) != nil {
		return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(statusReadEN, statusReadZH))
	}
	if status.BootID != boot {
		return Status{BootID: boot}, nil
	}
	staleGrant := status.GrantID != emptyField && status.GrantID != grantID(readAutostart(filepath.Dir(path)))
	if staleGrant || time.Since(status.LastHeartbeat) >= constant.AgentOfflineSeconds*time.Second {
		status.Connected = false
	}
	return status, nil
}

// Stop 固定最初读到的批次，只写停止标志，绝不对状态文件里的 PID 发信号。
func Stop(ctx context.Context) error {
	_, err := StopWithResult(ctx)
	return err
}

// StopWithResult 只有写入停止标志且确认原批次已退出时才返回 true。未运行时返回 false, nil。
func StopWithResult(ctx context.Context) (bool, error) {
	paths, err := config.DefaultPaths()
	if err != nil {
		return false, ierr.New(ierr.ErrInternal, i18n.Text(stopFailedEN, stopFailedZH))
	}
	boot, err := requestStop(ctx, paths)
	if err != nil {
		return false, ierr.New(ierr.ErrInternal, i18n.Text(stopFailedEN, stopFailedZH))
	}
	if boot == emptyField {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	tick := time.Tick(statusInterval)
	for {
		select {
		case <-ctx.Done():
		case <-tick:
			current, err := activeBoot(paths.Root)
			if err != nil {
				return false, ierr.New(ierr.ErrInternal, i18n.Text(statusReadEN, statusReadZH))
			}
			if current == boot {
				continue
			}
			// 文件检查可能跨过截止时间，定时器回调也可能尚未调度。
			if ctx.Err() == nil && time.Now().Before(deadline) {
				return true, nil
			}
		}
		return false, ierr.New(ierr.ErrInternal, i18n.Text(stopTimeoutEN, stopTimeoutZH))
	}
}

// 只在确定批次并撤权时与 start 互斥。等待退出期间不得再次清除用户的新授权。
func requestStop(ctx context.Context, paths config.Paths) (string, error) {
	if _, err := os.Lstat(filepath.Join(paths.Root, agentDirName)); errors.Is(err, os.ErrNotExist) {
		return emptyField, nil
	}
	guard, err := lockAutostart(ctx, paths)
	if err != nil {
		return emptyField, err
	}
	defer closeFile(guard)
	boot, err := activeBoot(paths.Root)
	if err != nil {
		return emptyField, err
	}
	if err := disableAutostart(paths); err != nil || boot == emptyField {
		return emptyField, err
	}
	marker := filepath.Join(paths.Root, agentDirName, stopPrefix+boot)
	return boot, atomicfile.Write(marker, nil, privateFileMode)
}

func stopRequested(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && ownerMatches(info)
}
