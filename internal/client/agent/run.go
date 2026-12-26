package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

type readySink interface {
	Write([]byte) (int, error)
}

// serveOutcome 区分握手失败码与是否需要监督者重启。
type serveOutcome struct {
	code        byte
	restartable bool
	reload      bool
	err         error
}

type discardSink struct{}

func (discardSink) Write(p []byte) (int, error) { return len(p), nil }

func failureOutcome(ready readySink, code byte, restartable bool) serveOutcome {
	return serveOutcome{code: code, restartable: restartable, err: notifyFailure(ready, code)}
}

func isRestartableRunError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrConfigChanged) || errors.Is(err, ierr.ErrUnauthorized) || errors.Is(err, ierr.ErrNoPermission) ||
		errors.Is(err, ierr.ErrBadRequest) {
		return false
	}
	return true
}

// Run 在前台运行守护进程，供 launchd / systemd 直接监督。
// 显式停止与不可恢复错误返回 nil（exit 0），避免监督者反复重启；可恢复故障返回错误（exit 1）。
func Run(ctx context.Context, version string) error {
	needsStart := os.Getenv(restartWorkerEnv) != emptyField
	defer func() {
		if needsStart {
			_, _ = fmt.Fprintln(os.Stderr, i18n.Text(manualStartEN, manualStartZH))
		}
	}()
	paths, err := config.DefaultPaths()
	if err != nil {
		return err
	}
	dirPath := filepath.Join(paths.Root, agentDirName)
	if !needsStart && readAutostart(dirPath) == emptyField {
		// 已显式停止（无标记）时静默退出；遗留空标记则需要用户重新确认。
		_, err := os.Lstat(filepath.Join(dirPath, autostartFileName))
		needsStart = err == nil
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	in, err := newStartup(ctx, cwd, version)
	if err != nil {
		return nil
	}
	if !needsStart && !in.autostartEnabled() {
		needsStart = true
		return nil
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := openAgentDir(in.paths.Root)
	if err != nil {
		return nil
	}
	defer closeFile(dir)
	lock, err := lockDaemon(dir, uuid.NewString())
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	}
	if err != nil {
		return nil
	}
	defer closeFile(lock.file)
	if !in.acceptHandover(ctx, lock) || !in.bindGrant(ctx, lock) {
		needsStart = true
		return nil
	}
	needsStart = false
	defer func() { _ = os.Remove(lock.marker) }() //nolint:errcheck // 信号或鉴权失败退出时没有停止标志。
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go lock.watch(ctx, cancel)
	accepted := make(chan struct{})
	close(accepted)
	outcome := in.serve(ctx, lock, discardSink{}, accepted)
	if outcome.restartable {
		if outcome.err != nil {
			return outcome.err
		}
		return ierr.New(ierr.ErrInternal, startErrorZH)
	}
	return nil
}
