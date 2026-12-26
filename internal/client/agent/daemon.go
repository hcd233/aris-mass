package agent

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/client/agent/codex"
	"github.com/hcd233/aris-mass/internal/client/agent/native"
	"github.com/hcd233/aris-mass/internal/client/agent/pi"
	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/config"
	"github.com/hcd233/aris-mass/internal/client/executable"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/samber/lo"
)

type startup struct {
	paths   config.Paths
	cfg     config.Config
	source  string
	cwd     string
	start   os.FileInfo
	binary  string
	image   os.FileInfo
	dirID   string
	version string
	name    string
	origin  string
}

func startError() error {
	return ierr.New(ierr.ErrInternal, i18n.Text(startErrorEN, startErrorZH))
}

// Start 重新执行当前二进制。只有子进程持锁、注册并保存首份状态后才确认接单。
func Start(ctx context.Context, cwd, version string) (Status, error) {
	return StartWithNotice(ctx, cwd, version, nil, nil)
}

func newStartup(ctx context.Context, cwd, version string) (startup, error) {
	cwd, err := filepath.EvalSymlinks(cwd)
	if err != nil || !filepath.IsAbs(cwd) {
		return startup{}, startError()
	}
	// 工作目录由内核持有；仅解析路径无法察觉同名目录已被替换。
	start, err := os.Stat(cwd)
	if err != nil {
		return startup{}, startError()
	}
	stat, ok := start.Sys().(*syscall.Stat_t)
	if !ok {
		return startup{}, startError()
	}
	paths, err := config.DefaultPaths()
	if err != nil {
		return startup{}, startError()
	}
	cfg, source, err := config.LoadWithSource(ctx, paths)
	if err != nil || source == emptyField || cfg.Host == emptyField || cfg.APIKey == emptyField {
		return startup{}, ierr.New(ierr.ErrValidation, i18n.Text(initRequiredEN, initRequiredZH))
	}
	origin, err := api.AgentOrigin(cfg.Host, cfg.APIKey)
	if err != nil {
		return startup{}, ierr.New(ierr.ErrValidation, i18n.Text(invalidOriginEN, invalidOriginZH))
	}
	name, err := os.Hostname()
	if err != nil {
		return startup{}, startError()
	}
	in := startup{
		paths: paths, cfg: cfg, source: source, cwd: cwd, version: version, name: name, origin: origin.String(),
		start: start, dirID: fmt.Sprintf(directoryIDFormat, stat.Dev, stat.Ino),
	}
	// Linux 替换在运行的文件后 /proc/self/exe 可能已指向删除的 inode，提前保存真实路径。
	in.binary, err = executable.Path()
	if err != nil {
		return startup{}, startError()
	}
	in.image, err = os.Lstat(in.binary)
	if err != nil || !in.sameDirectory() {
		return startup{}, startError()
	}
	return in, nil
}

// StartWithNotice 在父进程启动后台实例前通知调用方本次已校验的服务地址，并尝试启用系统监督服务。
func StartWithNotice(ctx context.Context, cwd, version string, notice, warn func(string)) (Status, error) {
	if os.Getenv(foregroundEnv) == foregroundEnabled {
		return Status{}, Run(ctx, version)
	}
	in, err := newStartup(ctx, cwd, version)
	if err != nil {
		return Status{}, err
	}
	if os.Getenv(daemonEnv) == childEnabled {
		return Status{}, in.child(ctx)
	}
	if notice != nil {
		notice(in.origin)
	}
	if err := in.enableAutostart(ctx, emptyField); err != nil {
		return Status{}, startError()
	}
	return in.startAuthorized(ctx, warn)
}

func (s startup) startAuthorized(ctx context.Context, warn func(string)) (Status, error) {
	if err := installService(s.binary, trustedPathDirs(os.Getenv(pathEnv))); err != nil {
		warnService(warn, serviceInstallWarningEN, serviceInstallWarningZH)
	} else {
		before := s.lastBoot()
		activation, cancel := context.WithTimeout(ctx, startTimeout)
		requested, err := activateService(activation, s.paths)
		cancel()
		if requested {
			return s.waitForService(ctx, emptyField, before)
		}
		if err != nil {
			warnService(warn, serviceActivateWarningEN, serviceActivateWarningZH)
		}
	}
	if !s.autostartEnabled() {
		return Status{}, startError()
	}
	return s.launchBackground(ctx)
}

func (s startup) launchBackground(ctx context.Context) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	return s.launch(ctx)
}

func warnService(warn func(string), en, zh string) {
	if warn != nil {
		warn(i18n.Text(en, zh))
	}
}

// 控制管道只传配置与启动目录的摘要，以及父进程确认。密钥不经过参数或环境变量。
func (s startup) fingerprint() [sha256.Size]byte {
	fields := []string{s.source, s.cfg.Host, s.cfg.APIKey, s.cwd, s.dirID, s.version, s.name}
	return sha256.Sum256([]byte(strings.Join(fields, digestSeparator)))
}

func (s startup) sameDirectory() bool {
	info, err := os.Lstat(s.cwd)
	return err == nil && info.IsDir() && os.SameFile(s.start, info)
}

// 只向私有状态文件写入本批次的配置校验值，不保存密钥或跨批次的账号标识。
func (s startup) configID(boot string) string {
	return s.configDigest(boot, s.cfg.Host)
}

func (s startup) configDigest(scope, host string) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.APIKey))
	mac.Write([]byte(strings.Join([]string{scope, s.source, host}, digestSeparator)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s startup) launch(ctx context.Context) (Status, error) {
	ready, notify, err := os.Pipe()
	if err != nil {
		return Status{}, startError()
	}
	defer closeFile(ready)
	control, confirm, err := os.Pipe()
	if err != nil {
		closeFile(notify)
		return Status{}, startError()
	}
	// 保留启动时的绝对 PATH 项，原生脚本的解释器也不能从工作目录解析。
	dirs := lo.Filter(filepath.SplitList(os.Getenv(pathEnv)), func(dir string, _ int) bool { return filepath.IsAbs(dir) })
	// 当前二进制和固定参数，后台进程独立于启动命令的上下文。
	cmd := exec.CommandContext(context.WithoutCancel(ctx), s.binary, agentDirName, startCommand) //nolint:gosec // 无外部参数。
	cmd.Env = append(os.Environ(),
		daemonEnv+envSeparator+childEnabled,
		pathEnv+envSeparator+strings.Join(dirs, string(os.PathListSeparator)),
	)
	cmd.Dir = s.cwd
	cmd.ExtraFiles = []*os.File{notify, control}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	closeFile(notify)
	closeFile(control)
	if err != nil {
		closeFile(confirm)
		return Status{}, startError()
	}
	status, err := s.await(ctx, ready, confirm, cmd.Process.Pid)
	closeFile(confirm)
	if err != nil || status.PID != cmd.Process.Pid {
		// 配置在注册期间改变时，让子进程按原身份下线；超过启动期限只终止本次子进程。
		stop := context.AfterFunc(ctx, func() {
			_ = cmd.Process.Kill() //nolint:errcheck // 子进程可能已退出。
		})
		_ = cmd.Wait() //nolint:errcheck // 保留握手结果。
		stop()
	} else {
		go func() { _ = cmd.Wait() }() //nolint:errcheck // 后台进程的退出状态不再影响本次启动。
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && err != nil {
		return Status{}, ierr.New(ierr.ErrInternal, i18n.Text(startTimeoutEN, startTimeoutZH))
	}
	return status, err
}

func (s startup) await(ctx context.Context, ready, confirm *os.File, pid int) (Status, error) {
	stop := context.AfterFunc(ctx, func() { closeFile(ready) })
	defer stop()
	digest := s.fingerprint()
	if _, err := confirm.Write(digest[:]); err != nil {
		return Status{}, startError()
	}
	var code [handshakeSize]byte
	if _, err := io.ReadFull(ready, code[:]); err != nil {
		return Status{}, startError()
	}
	switch code[firstByte] {
	case alreadyRunning:
		return s.waitRegistered(ctx)
	case authFailed:
		return Status{}, ierr.New(ierr.ErrUnauthorized, i18n.Text(authErrorEN, authErrorZH))
	case protocolRejected:
		return Status{}, ierr.New(ierr.ErrBadRequest, i18n.Text(protocolErrorEN, protocolErrorZH))
	case registerFailed:
		return Status{}, ierr.New(ierr.ErrProxySend, i18n.Text(registerErrorEN, registerErrorZH))
	case configChanged:
		return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(configChangedEN, configChangedZH))
	case started:
		status, err := ReadStatus(ctx)
		if err != nil || status.PID != pid || !s.sameDirectory() || !s.currentGrant(status) {
			return Status{}, startError()
		}
		if _, err := confirm.Write(code[:]); err != nil {
			return Status{}, startError()
		}
		status.Name, status.Host = s.name, s.origin
		return status, nil
	default:
		return Status{}, startError()
	}
}

func (s startup) sameConfig(ctx context.Context) bool {
	cfg, source, err := config.LoadWithSource(ctx, s.paths)
	return err == nil && source == s.source && cfg == s.cfg
}

func (s startup) waitRegistered(ctx context.Context) (Status, error) {
	tick := time.Tick(statusInterval)
	for {
		status, err := ReadStatus(ctx)
		if err != nil || status.BootID == emptyField {
			return Status{}, startError()
		}
		marker := filepath.Join(s.paths.Root, agentDirName, stopPrefix+status.BootID)
		if stopRequested(marker) {
			return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(stoppingEN, stoppingZH))
		}
		if status.PID != pendingPID {
			if !s.sameConfig(ctx) || status.ConfigID != s.configID(status.BootID) {
				return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(activeConfigChangedEN, activeConfigChangedZH))
			}
			if !s.currentGrant(status) {
				return Status{}, ierr.New(ierr.ErrValidation, i18n.Text(stoppingEN, stoppingZH))
			}
			return status, nil
		}
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-tick:
		}
	}
}

func childPipe(fd uintptr) *os.File {
	var stat syscall.Stat_t
	if syscall.Fstat(int(fd), &stat) != nil || stat.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return nil
	}
	syscall.CloseOnExec(int(fd))
	return os.NewFile(fd, agentDirName)
}

func (s startup) child(parent context.Context) error {
	ready, control := childPipe(readyFD), childPipe(controlFD)
	if ready == nil || control == nil || os.Unsetenv(daemonEnv) != nil {
		return startError()
	}
	defer closeFile(control)
	defer closeFile(ready)
	var expected [sha256.Size]byte
	if _, err := io.ReadFull(control, expected[:]); err != nil || expected != s.fingerprint() {
		return notifyFailure(ready, configChanged)
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := openAgentDir(s.paths.Root)
	if err != nil {
		return err
	}
	defer closeFile(dir)
	lock, err := lockDaemon(dir, uuid.NewString())
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return notifyFailure(ready, alreadyRunning)
	}
	if err != nil {
		return err
	}
	defer closeFile(lock.file)
	if !s.bindGrant(ctx, lock) {
		return notifyFailure(ready, configChanged)
	}
	defer func() { _ = os.Remove(lock.marker) }() //nolint:errcheck // 信号或鉴权失败退出时没有停止标志。
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go lock.watch(ctx, cancel)
	// 父进程提前退出会关闭控制管道，即使此时正在等设备锁，也要退出本批次。
	accepted := make(chan struct{})
	go func() {
		var ack [handshakeSize]byte
		if _, err := io.ReadFull(control, ack[:]); err != nil || ack[firstByte] != started {
			cancel()
			return
		}
		close(accepted)
	}()
	outcome := s.serve(ctx, lock, ready, accepted)
	return outcome.err
}

func notifyFailure(ready readySink, code byte) error {
	_, err := ready.Write([]byte{code})
	return err
}

// 设备锁可能等待很久。注册、握手确认和换版前都要复核目录、守护批次和同一份有效授权。
func (s startup) canRegister(lock *daemonLock) bool {
	return lock.valid() && s.sameDirectory() && s.matchesGrant(lock.grant)
}

func (s startup) serveOnce(ctx context.Context, lock *daemonLock, ready readySink, accepted <-chan struct{}) (result serveOutcome) {
	events := NewEventLog(lock.file, lock.boot)
	defer events.Close()
	startedAt := time.Now()
	stopped := LogEntry{Level: enum.AgentLogInfo, Event: enum.AgentLogStopped}
	defer func() {
		stopped.Duration = time.Since(startedAt)
		events.Record(stopped)
	}()
	events.Record(LogEntry{Level: enum.AgentLogInfo, Event: enum.AgentLogStarted, PID: os.Getpid()})
	registrationFailed := func(reason, traceID string) {
		if ctx.Err() == nil {
			events.Record(LogEntry{
				Level: enum.AgentLogError, Event: enum.AgentLogRegistrationFailed,
				Reason: reason, TraceID: traceID, Duration: time.Since(startedAt),
			})
		}
	}
	device, err := loadDevice(ctx, s.paths.Root)
	if err != nil {
		registrationFailed(enum.AgentLogReasonLocal, logEmpty)
		return serveOutcome{code: configChanged, err: err}
	}
	client, err := api.NewAgentClient(s.cfg.Host, s.cfg.APIKey, device)
	if err != nil {
		events.Record(LogEntry{Level: enum.AgentLogWarn, Event: enum.AgentLogConfigChanged})
		return failureOutcome(ready, configChanged, false)
	}
	d := &daemon{client: client, lock: lock, events: events, startup: s}
	runner := NewRunner(RunnerInput{
		Paths: s.paths, Config: s.cfg, Source: s.source, Poll: d.poll, Event: client.Event, Events: events,
	})
	if err := runner.checkConfig(ctx); err != nil {
		return failureOutcome(ready, configChanged, false)
	}
	if !s.canRegister(lock) {
		return serveOutcome{code: configChanged, err: context.Canceled}
	}
	boot := lock.boot
	registration, err := client.Register(ctx, wire.RegisterInput{
		BootID: boot, Name: s.name, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Version: s.version, ProtocolVersion: constant.AgentProtocolVersion,
	})
	if err != nil {
		if ctx.Err() != nil {
			return serveOutcome{err: ctx.Err()}
		}
		registrationFailed(systemReason(err), api.TraceID(err))
		switch {
		case errors.Is(err, ierr.ErrUnauthorized), errors.Is(err, ierr.ErrNoPermission):
			return failureOutcome(ready, authFailed, false)
		case errors.Is(err, ierr.ErrBadRequest):
			return failureOutcome(ready, protocolRejected, false)
		default:
			return failureOutcome(ready, registerFailed, true)
		}
	}
	defer func() {
		if !result.reload {
			lock.markStopping()
		}
		d.offline(ctx, result.reload)
	}()
	if err := runner.checkConfig(ctx); err != nil {
		return failureOutcome(ready, configChanged, false)
	}
	runner.input.Catalog = NewCatalog(CatalogInput{
		BootID: boot, CWD: s.cwd, Registration: registration, Discover: discover, Report: d.report, Events: events,
	})
	catalog := runner.input.Catalog
	if catalog.input.CWD != s.cwd || !os.SameFile(catalog.start, s.start) || !s.sameDirectory() {
		registrationFailed(enum.AgentLogReasonLocal, logEmpty)
		return serveOutcome{code: configChanged, err: startError()}
	}
	d.status = Status{
		BootID: boot, PID: os.Getpid(), Version: s.version, CWD: s.cwd, Connected: true, LastHeartbeat: time.Now(),
		ConfigID: s.configID(boot), GrantID: grantID(lock.grant), CanRestart: true,
		Codex: initialTool(enum.AgentHarnessCodex), Pi: initialTool(enum.AgentHarnessPi), LogFailed: events.Failed(),
	}
	if err := d.status.save(ctx, lock); err != nil {
		if !errors.Is(err, context.Canceled) {
			registrationFailed(enum.AgentLogReasonLocal, logEmpty)
		}
		return serveOutcome{restartable: !errors.Is(err, context.Canceled), err: err}
	}
	// 启动命令提前退出时管道断开，绝不在没有父进程确认的情况下开始轮询。
	if _, err := ready.Write([]byte{started}); err != nil {
		return serveOutcome{err: err}
	}
	select {
	case <-ctx.Done():
		return serveOutcome{err: ctx.Err()}
	case <-accepted:
		if ctx.Err() != nil || !s.canRegister(lock) {
			return serveOutcome{err: context.Canceled}
		}
		events.Record(LogEntry{
			Level: enum.AgentLogInfo, Event: enum.AgentLogRegistered, Duration: time.Since(startedAt),
		})
		err := d.run(ctx, runner)
		return runOutcome(err, &stopped)
	}
}

// 旧批次在线时服务端会拒绝新批次注册。切换时重试到心跳失效为止；普通停止仍只做一次短收尾。
func (d *daemon) offline(ctx context.Context, reload bool) {
	if reload {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, constant.AgentOfflineSeconds*time.Second)
		defer cancel()
	} else {
		ctx = context.WithoutCancel(ctx)
	}
	delay := time.Second
	for {
		attempt, cancel := context.WithTimeout(ctx, drainTimeout)
		_, err := d.client.Offline(attempt, wire.OfflineInput{BootID: d.lock.boot})
		cancel()
		if !reload || !api.IsAgentRetryable(err) || waitRetry(ctx, &delay) != nil {
			return
		}
	}
}

func runOutcome(err error, stopped *LogEntry) serveOutcome {
	// 这是原样传递的控制信号。ierr.Is 比较的是业务类别，会把其他内部错误也判作重启。
	if err == errRestart {
		return serveOutcome{reload: true}
	}
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrConfigChanged) {
		stopped.Level, stopped.Reason = enum.AgentLogWarn, systemReason(err)
		stopped.TraceID = api.TraceID(err)
	}
	return serveOutcome{restartable: isRestartableRunError(err), err: err}
}

// 只在控制面边界按哨兵分类，未知错误不附原因，也不读取原始错误文本。
func systemReason(err error) string {
	switch {
	case errors.Is(err, ierr.ErrUnauthorized), errors.Is(err, ierr.ErrNoPermission):
		return enum.AgentLogReasonAuth
	case errors.Is(err, ierr.ErrProxySend):
		return enum.AgentLogReasonNetwork
	case errors.Is(err, ierr.ErrProxyResponse), errors.Is(err, ierr.ErrBadRequest),
		errors.Is(err, ierr.ErrTooManyRequests), errors.Is(err, ierr.ErrResourceLocked),
		errors.Is(err, ierr.ErrDataExists), errors.Is(err, ierr.ErrDataNotExists):
		return enum.AgentLogReasonRejected
	case errors.Is(err, ierr.ErrDTOMarshal), errors.Is(err, ierr.ErrProxyRequest), errors.Is(err, ierr.ErrInternal):
		return enum.AgentLogReasonLocal
	default:
		return emptyField
	}
}

var harnesses = map[string]func(string) native.Adapter{
	enum.AgentHarnessCodex: codex.New,
	enum.AgentHarnessPi:    func(path string) native.Adapter { return pi.New(path, emptyField) },
}

func discover(name string) native.Adapter {
	build := harnesses[name]
	if build == nil {
		return nil
	}
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return nil
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil
	}
	return build(path)
}

func initialTool(name string) ToolStatus {
	if discover(name) == nil {
		return ToolStatus{Status: enum.AgentStatusMissing}
	}
	return ToolStatus{}
}

type daemon struct {
	startup startup
	client  *api.AgentClient
	events  *EventLog
	lock    *daemonLock
	mu      sync.Mutex
	status  Status
}

func (d *daemon) poll(ctx context.Context, in wire.PollInput) (wire.PollResult, error) {
	if !d.lock.valid() {
		return wire.PollResult{}, context.Canceled
	}
	out, err := d.client.Poll(ctx, in)
	if err == nil && !d.lock.valid() {
		return wire.PollResult{}, context.Canceled
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if ctx.Err() == nil && d.status.Connected != (err == nil) {
		if err == nil {
			d.events.Record(LogEntry{Level: enum.AgentLogInfo, Event: enum.AgentLogReconnected})
		} else if api.IsAgentRetryable(err) {
			d.events.Record(LogEntry{
				Level: enum.AgentLogWarn, Event: enum.AgentLogDisconnected,
				Reason: systemReason(err), TraceID: api.TraceID(err),
			})
		}
	}
	d.status.Connected = err == nil
	if err == nil {
		d.status.LastHeartbeat = time.Now()
	}
	return out, err
}

func (d *daemon) report(ctx context.Context, in wire.ReportInput) (wire.ReportResult, error) {
	out, err := d.client.Report(ctx, in)
	if err == nil && out.Committed {
		d.mu.Lock()
		d.status.LastSync = time.Now()
		d.mu.Unlock()
	}
	return out, err
}

func toolStatus(tool *toolCatalog) ToolStatus {
	summary := tool.summary
	return ToolStatus{
		Status: summary.Status, Workspaces: summary.WorkspaceCount,
		Sessions: summary.SessionCount, Skipped: tool.skipped,
	}
}

func (d *daemon) snapshot(runner *Runner) Status {
	d.mu.Lock()
	status := d.status
	d.mu.Unlock()
	catalog := runner.input.Catalog
	catalog.mu.Lock()
	codexTool, piTool := catalog.tools[enum.AgentHarnessCodex], catalog.tools[enum.AgentHarnessPi]
	status.Codex, status.Pi = toolStatus(codexTool), toolStatus(piTool)
	status.SyncFailed = codexTool.hasSyncFailure || piTool.hasSyncFailure
	catalog.mu.Unlock()
	status.Active = runner.Active()
	status.LastIssue = runner.LastIssue()
	status.LogFailed = d.events.Failed()
	return status
}

func (d *daemon) run(ctx context.Context, runner *Runner) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	last := d.status
	done := make(chan error, resultBuffer)
	go func() { done <- runner.Run(ctx) }()
	tick := time.Tick(statusInterval)
	for {
		select {
		case err := <-done:
			return err
		case <-tick:
			if runner.checkConfig(ctx) != nil {
				cancel()
				return <-done
			}
			if !last.RestartPending && d.startup.restartRequested(d.lock) {
				runner.beginDrain()
				d.mu.Lock()
				d.status.RestartPending = true
				d.mu.Unlock()
			}
			current := d.snapshot(runner)
			if current != last {
				if err := current.save(ctx, d.lock); err != nil {
					cancel()
					<-done
					return err
				}
				last = current
			}
		}
	}
}
