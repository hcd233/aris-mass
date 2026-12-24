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
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Status 只持久化本次启动及同步摘要。BootID 非空表示持锁，PID 为零表示仍在注册。
type Status struct {
	BootID        string     `json:"bootId"`
	ConfigID      string     `json:"configId"`
	PID           int        `json:"pid"`
	Version       string     `json:"version"`
	CWD           string     `json:"cwd"`
	Connected     bool       `json:"connected"`
	LastHeartbeat time.Time  `json:"lastHeartbeat"`
	LastSync      time.Time  `json:"lastSync,omitzero"`
	Active        int        `json:"active"`
	LastIssue     string     `json:"lastIssue,omitempty"`
	Codex         ToolStatus `json:"codex"`
	Pi            ToolStatus `json:"pi"`
	Host          string     `json:"-"`
	Name          string     `json:"-"`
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
	return atomicfile.Write(filepath.Join(lock.dir.Name(), statusFileName), data, 0o600)
}

func closeFile(file *os.File) {
	_ = file.Close() //nolint:errcheck // 只读文件、进程管道和锁，写入结果单独检查。
}

func privateFile(path string, flags int) (*os.File, error) {
	f, err := os.OpenFile(path, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600) //nolint:gosec // 私有目录内的固定文件名，禁止跟随符号链接。
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || info.Mode() != 0o600 || !ownerMatches(info) {
		closeFile(f)
		return nil, ierr.New(ierr.ErrValidation, "Agent 文件权限或归属异常")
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
	if _, err := lock.WriteString(boot); err != nil {
		closeFile(lock)
		return nil, err
	}
	if err := lock.Truncate(int64(len(boot))); err != nil {
		closeFile(lock)
		return nil, err
	}
	return &daemonLock{file: lock, dir: dir, boot: boot, marker: filepath.Join(dir.Name(), stopPrefix+boot)}, nil
}

type daemonLock struct {
	file   *os.File
	dir    *os.File
	boot   string
	marker string
}

// flock 锁定的是已打开的文件。路径或文件内的批次被替换后，旧进程不再拥有本机控制权。
func lockBoot(lock *os.File) string {
	data, err := io.ReadAll(io.NewSectionReader(lock, 0, maxStatusBytes))
	if err != nil || !wire.ValidTaskID(string(data)) {
		return ""
	}
	held, err := lock.Stat()
	if err != nil {
		return ""
	}
	current, err := os.Lstat(lock.Name())
	if err != nil || !os.SameFile(held, current) || current.Mode() != 0o600 || !ownerMatches(current) {
		return ""
	}
	return string(data)
}

func (l *daemonLock) valid() bool {
	return lockBoot(l.file) == l.boot && !stopRequested(l.marker)
}

// 信号或认证失败退出时也标记收尾，不能把等待下线的旧批次当作启动成功。
func (l *daemonLock) markStopping() {
	if l.valid() {
		_ = atomicfile.Write(l.marker, nil, 0o600) //nolint:errcheck // 尽力通知并发启动，随后释放锁。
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
		return "", nil
	}
	dir, err := openAgentDir(root)
	if err != nil {
		return "", err
	}
	defer closeFile(dir)
	lock, err := privateFile(filepath.Join(dir.Name(), daemonLockName), os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer closeFile(lock)
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		return "", nil
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		return "", err
	}
	boot := lockBoot(lock)
	if boot == "" {
		return "", ierr.New(ierr.ErrValidation, "无法确认当前 Agent 启动批次")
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
		return Status{}, err
	}
	boot, err := activeBoot(paths.Root)
	if err != nil || boot == "" {
		return Status{}, err
	}
	path := filepath.Join(paths.Root, agentDirName, statusFileName)
	file, err := privateFile(path, os.O_RDONLY)
	if errors.Is(err, os.ErrNotExist) {
		return Status{BootID: boot}, nil
	}
	if err != nil {
		return Status{}, err
	}
	defer closeFile(file)
	raw, err := io.ReadAll(io.LimitReader(file, maxStatusBytes))
	var status Status
	if err != nil || sonic.Unmarshal(raw, &status) != nil {
		return Status{}, ierr.New(ierr.ErrValidation, "无法读取 Agent 状态")
	}
	if status.BootID != boot {
		return Status{BootID: boot}, nil
	}
	if time.Since(status.LastHeartbeat) >= constant.AgentOfflineSeconds*time.Second {
		status.Connected = false
	}
	return status, nil
}

// Stop 固定最初读到的批次，只写停止标志，绝不对状态文件里的 PID 发信号。
func Stop(ctx context.Context) error {
	paths, err := config.DefaultPaths()
	if err != nil {
		return err
	}
	boot, err := activeBoot(paths.Root)
	if err != nil || boot == "" {
		return err
	}
	marker := filepath.Join(paths.Root, agentDirName, stopPrefix+boot)
	if err := atomicfile.Write(marker, nil, 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	tick := time.Tick(statusInterval)
	for {
		select {
		case <-ctx.Done():
			return ierr.New(ierr.ErrInternal, "等待 Agent 停止超时，请检查 aris agent status")
		case <-tick:
			current, err := activeBoot(paths.Root)
			if err != nil || current != boot {
				return err
			}
		}
	}
}

func stopRequested(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && ownerMatches(info)
}
