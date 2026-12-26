package agent_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
	"github.com/hcd233/aris-mass/internal/client/config"
)

const testLogBoot = "3f464abb-4879-42c7-a2bd-923f88fabdd1"

func holdLogLock(t *testing.T, root string) *os.File {
	t.Helper()
	dir, err := os.OpenRoot(filepath.Join(root, "agent"))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	lock, err := dir.OpenFile("daemon.lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lock.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Error(err)
		}
	})
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err := lock.WriteString(testLogBoot); err != nil {
		t.Fatal(err)
	}
	return lock
}

func TestAgentTraceLog(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	log := agent.NewEventLog(holdLogLock(t, root), testLogBoot)
	for _, line := range []string{tracedWarning, strings.Replace(tracedWarning, traceForLogs, "private-data", 1)} {
		var entry agent.LogEntry
		if err := sonic.UnmarshalString(line, &entry); err != nil {
			t.Fatal(err)
		}
		log.Record(entry)
	}
	log.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !log.Failed() || strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), traceForLogs) {
		t.Fatal("write must keep the valid trace and reject the tampered entry")
	}
}

func TestLogPermissions(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"symlink", "hardlink", "directory", "fifo", "wrong mode"} {
		for _, suffix := range []string{"", ".1"} {
			t.Run(kind+suffix, func(t *testing.T) {
				t.Parallel()
				root, path := logPath(t)
				lock := holdLogLock(t, root)
				outside := filepath.Join(root, "SECRET")
				writeLog(t, outside, logStart)
				unsafePath := path + suffix
				var err error
				switch kind {
				case "symlink":
					err = os.Symlink(outside, unsafePath)
				case "hardlink":
					err = os.Link(outside, unsafePath)
				case "directory":
					err = os.Mkdir(unsafePath, 0o700)
				case "fifo":
					err = syscall.Mkfifo(unsafePath, 0o600)
				case "wrong mode":
					writeLog(t, unsafePath, logFailure)
					err = os.Chmod(unsafePath, 0o400)
				}
				if err != nil {
					t.Fatal(err)
				}
				if suffix != "" {
					writeLog(t, path, logStart)
					if err := os.Truncate(path, 5<<20); err != nil {
						t.Fatal(err)
					}
				}
				checkLogAccess(t, root, lock)
				data, err := os.ReadFile(outside)
				if err != nil || string(data) != logStart {
					t.Fatalf("链接目标不应被改写：%v", err)
				}
				if suffix != "" {
					info, err := os.Stat(path)
					if err != nil || info.Size() != 5<<20 {
						t.Fatal("非安全备份被轮转覆盖")
					}
				}
			})
		}
	}
}

func checkLogAccess(t *testing.T, root string, lock *os.File) {
	t.Helper()
	err := agent.ReadLogs(
		t.Context(),
		root,
		agent.LogOptions{},
		func(agent.LogEntry) error { t.Error("不可回放异常文件"); return context.Canceled },
		nil,
	)
	if !errors.Is(err, agent.ErrLogAccess) || strings.Contains(err.Error(), root) {
		t.Fatalf("应返回不含路径的权限错误: %v", err)
	}
	log := agent.NewEventLog(lock, testLogBoot)
	log.Record(agent.LogEntry{Level: "info", Event: "started"})
	log.Close()
	if !log.Failed() {
		t.Fatal("写入失败必须暴露给状态页")
	}
}

func TestLogUnsafeDirectory(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"root link", "agent link", "agent mode", "regular file"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, path := logPath(t)
			lock := holdLogLock(t, root)
			dir := filepath.Dir(path)
			if name == "root link" {
				dir = root
			}
			if name == "agent mode" {
				base, err := os.OpenRoot(root)
				if err != nil {
					t.Fatal(err)
				}
				defer base.Close()
				if err := base.Chmod("agent", 0o500); err != nil {
					t.Fatal(err)
				}
				checkLogAccess(t, root, lock)
				if err := base.Chmod("agent", 0o700); err != nil {
					t.Fatal(err)
				}
				return
			}
			other := filepath.Join(t.TempDir(), "original")
			if err := os.Rename(dir, other); err != nil {
				t.Fatal(err)
			}
			if name == "regular file" {
				writeLog(t, dir, logWarn)
			} else if err := os.Symlink(other, dir); err != nil {
				t.Fatal(err)
			}
			checkLogAccess(t, root, lock)
		})
	}
}

func TestEventLogRequiresHeldLock(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	lock := holdLogLock(t, root)
	other, err := os.Open(filepath.Clean(lock.Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	for _, f := range []*os.File{other, lock} {
		if f == lock {
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
				t.Fatal(err)
			}
		}
		log := agent.NewEventLog(f, testLogBoot)
		log.Record(agent.LogEntry{Level: "info", Event: "started"})
		log.Close()
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) || !log.Failed() {
			t.Fatal("批次标识本身不应授予写权限")
		}
	}
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal("日志器不应接管守护锁")
	}
}

type pausedLogEncoder struct {
	sonic.API
	pause func()
}

func (e pausedLogEncoder) Marshal(v any) ([]byte, error) {
	if _, ok := v.(agent.LogEntry); ok {
		e.pause()
	}
	return e.API.Marshal(v)
}

func TestEventLogCloseTimeout(t *testing.T) {
	// 串行隔离临时 HOME 和 Sonic 编码入口，用真实 flock 验证超时后的交接顺序。
	t.Setenv("HOME", t.TempDir())
	paths, err := config.DefaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(paths.Root, "agent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		lock := holdLogLock(t, paths.Root)
		base, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer base.Close()
		next, err := base.OpenFile("daemon.lock", os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer next.Close()
		started, resume := make(chan struct{}), make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		defer release()
		original := sonic.ConfigDefault
		defer func() { sonic.ConfigDefault = original }()
		sonic.ConfigDefault = pausedLogEncoder{API: original, pause: sync.OnceFunc(func() { close(started); <-resume })}
		log := agent.NewEventLog(lock, testLogBoot)
		log.Record(agent.LogEntry{Level: "info", Event: "started"})
		<-started
		log.Record(agent.LogEntry{Level: "info", Event: "config_changed"})
		start := time.Now()
		log.Close()
		if !log.Failed() || time.Since(start) > 500*time.Millisecond {
			t.Error("超时应报告故障且不能拖延退出")
		}
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(next.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
			t.Errorf("旧写入未完成时新批次不应拿到守护锁：%v", err)
		}
		release()
		synctest.Wait()
		if err := syscall.Flock(int(next.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		const nextBoot = "887a9533-4549-4035-8869-a92da63fb67e"
		if _, err := next.WriteAt([]byte(nextBoot), 0); err != nil {
			t.Fatal(err)
		}
		current := agent.NewEventLog(next, nextBoot)
		current.Record(agent.LogEntry{Level: "info", Event: "registered"})
		current.Close()
		entries, invalid := readLog(t, paths.Root, agent.LogOptions{Tail: 10})
		if current.Failed() || invalid != 0 || len(entries) != 2 || entries[0].Event != "started" || entries[1].Event != "registered" {
			t.Fatalf("超时后只允许在途事件先于新批次完成，不再消费排队事件：%+v", entries)
		}
	})
}

func TestEventLogConcurrentClose(t *testing.T) {
	t.Parallel()
	root, _ := logPath(t)
	log := agent.NewEventLog(holdLogLock(t, root), testLogBoot)
	log.Record(agent.LogEntry{Level: "info", Event: "started"})
	var workers sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		workers.Go(func() { <-start; log.Record(agent.LogEntry{Level: "info", Event: "registered"}) })
	}
	for range 3 {
		workers.Go(func() { <-start; log.Close() })
	}
	close(start)
	workers.Wait()
	log.Record(agent.LogEntry{Level: "info", Event: "stopped"})
	entries, invalid := readLog(t, root, agent.LogOptions{Tail: 100})
	if !log.Failed() || invalid != 0 || len(entries) == 0 || entries[0].Event != "started" || entries[len(entries)-1].Event == "stopped" {
		t.Fatal("并发关闭不应吞掉已入队事件或接纳关闭后的事件")
	}
}

func TestEventLog(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	lock := holdLogLock(t, root)
	writeLog(t, path+".1", logWarn)
	writeLog(t, path, strings.Repeat("x", (5<<20)-len(logStart)-2)+"\n"+logStart)
	log := agent.NewEventLog(lock, testLogBoot)
	var wg sync.WaitGroup
	for n := range 32 {
		wg.Go(func() {
			log.Record(agent.LogEntry{Event: "tool_ready", Level: "info", Tool: "codex", Sessions: n + 1})
		})
	}
	wg.Wait()
	log.Close()
	if log.Failed() {
		t.Fatal("并发写入或轮转失败")
	}
	for _, file := range []string{path, path + ".1"} {
		info, err := os.Lstat(file)
		if err != nil || info.Mode() != 0o600 || info.Size() > 5<<20 {
			t.Fatalf("日志模式或大小错误：%v %v", info, err)
		}
	}
	entries, invalid := readLog(t, root, agent.LogOptions{Tail: 100})
	if invalid != 1 || len(entries) != 33 || entries[0].Event != "started" {
		t.Fatalf("未保留一个备份或有记录丢失：%d 条，%d 异常", len(entries), invalid)
	}
	seen := map[int]bool{}
	for _, e := range entries[1:] {
		if seen[e.Sessions] || e.Sessions < 1 || e.Sessions > 32 || e.Time.Location() != time.UTC || e.Time.IsZero() {
			t.Fatalf("错误记录: %+v", e)
		}
		seen[e.Sessions] = true
	}
	appendLog(t, path, "SECRET-partial")
	next := agent.NewEventLog(lock, testLogBoot)
	next.Record(agent.LogEntry{Level: "info", Event: "registered"})
	next.Close()
	entries, invalid = readLog(t, root, agent.LogOptions{Tail: 1})
	if invalid != 2 || len(entries) != 1 || entries[0].Event != "registered" || next.Failed() {
		t.Fatal("重启应隔开残留半行并追加完整记录")
	}
}

func TestEventLogRejectsUntrustedInputAndStaleLock(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	lock := holdLogLock(t, root)
	log := agent.NewEventLog(lock, testLogBoot)
	for _, entry := range []agent.LogEntry{
		{Level: "info", Event: "SECRET"},
		{Level: "SECRET", Event: "started"},
		{Level: "error", Event: "task_failed", Tool: "pi", Reason: "SECRET"},
		{Level: "info", Event: "task_started", Tool: "pi", Action: "SECRET"},
		{Level: "info", Event: "task_started", Tool: "pi", Duration: time.Second},
		{Level: "info", Event: "registered", PID: 123},
		{Level: "info", Event: "tool_ready", Tool: "SECRET"},
		{Level: "info", Event: "tool_ready", Tool: "pi", Skipped: -1},
	} {
		log.Record(entry)
	}
	log.Record(agent.LogEntry{Level: "info", Event: "started"})
	log.Close()
	if !log.Failed() {
		t.Fatal("拒绝事件不应被报告为成功")
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "SECRET") || strings.Count(string(data), "\n") != 1 {
		t.Fatalf("不允许写入任意字段：%v", err)
	}
	if err := os.Rename(lock.Name(), lock.Name()+".old"); err != nil {
		t.Fatal(err)
	}
	writeLog(t, lock.Name(), testLogBoot)
	stale := agent.NewEventLog(lock, testLogBoot)
	stale.Record(agent.LogEntry{Level: "info", Event: "registered"})
	stale.Close()
	entries, _ := readLog(t, root, agent.LogOptions{Tail: 10})
	if !stale.Failed() || len(entries) != 1 {
		t.Fatal("已替换的守护锁不允许继续写入")
	}
}
