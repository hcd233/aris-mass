package cron

import (
	"context"
	"os"
	"sync"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/conversation"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/hcd233/aris-mass/internal/logger"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// CronDeps 创建 cron 实例所需的依赖
type CronDeps struct {
	DB          *gorm.DB
	PoolManager *pool.PoolManager
	Cache       *redis.Client
	ThinkRepo   conversation.ThinkExtractRepository
}

// managedEntry 管理中的 cron 实例
type managedEntry struct {
	cron    Cron
	spec    string
	factory func(db *gorm.DB, poolManager *pool.PoolManager, cache *redis.Client, thinkRepo conversation.ThinkExtractRepository) Cron
}

// CronManager cron 实例热重载管理器
type CronManager struct {
	mu           sync.RWMutex
	entries      map[string]*managedEntry
	deps         CronDeps
	podID        string
	runCtx       context.Context
	cancel       context.CancelFunc
	listenerDone chan struct{}
	stopOnce     sync.Once
	stopDone     chan struct{}
}

// NewCronManager 构造 CronManager
func NewCronManager(deps CronDeps) *CronManager {
	podID, err := os.Hostname()
	if err != nil {
		podID = constant.CronDefaultModule
	}
	runCtx, cancel := context.WithCancel(context.Background())
	return &CronManager{
		runCtx:   runCtx,
		cancel:   cancel,
		stopDone: make(chan struct{}),
		entries:  make(map[string]*managedEntry),
		deps:     deps,
		podID:    podID,
	}
}

// Register 注册运行中的 cron 实例
func (m *CronManager) Register(name string, c Cron, spec string, factory func(db *gorm.DB, poolManager *pool.PoolManager, cache *redis.Client, thinkRepo conversation.ThinkExtractRepository) Cron) {
	if err := m.lockRunning(&m.mu); err != nil {
		// Register 接收的是已经启动的实例；不能把它留在停机快照之外。
		c.Stop()
		return
	}
	defer m.mu.Unlock()
	m.entries[name] = &managedEntry{
		cron:    c,
		spec:    spec,
		factory: factory,
	}
}

// StartListener 启动 Redis pub/sub 监听，接收来自其他 Pod 的 cron 变更通知
func (m *CronManager) StartListener(parentCtx context.Context) {
	if m.deps.Cache == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.runCtx.Err() != nil || m.listenerDone != nil {
		return
	}
	m.listenerDone = make(chan struct{})
	go func() {
		defer close(m.listenerDone)
		ctx, cancel := context.WithCancel(parentCtx)
		defer cancel()
		detach := context.AfterFunc(m.runCtx, cancel)
		defer detach()
		sub := m.deps.Cache.Subscribe(ctx, constant.CronReloadChannel)
		defer func() {
			if err := sub.Close(); err != nil {
				logger.WithCtx(ctx).Warn("[CronManager] Close reload subscription failed", zap.Error(err))
			}
		}()
		messages := sub.Channel()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-messages:
				if !ok {
					return
				}
				m.handleMessage(ctx, msg)
			}
		}
	}()
	logger.Logger().Info("[CronManager] Started pub/sub listener", zap.String("channel", constant.CronReloadChannel))
}

// cronReloadMsg Redis pub/sub 消息体
type cronReloadMsg struct {
	Action string `json:"action"`
	Name   string `json:"name"`
	Pod    string `json:"pod"`
}

// handleMessage 处理来自 Redis pub/sub 的 cron 变更消息
func (m *CronManager) handleMessage(ctx context.Context, msg *redis.Message) {
	var payload cronReloadMsg
	if err := sonic.Unmarshal([]byte(msg.Payload), &payload); err != nil {
		logger.Logger().Error("[CronManager] Failed to unmarshal reload message", zap.Error(err))
		return
	}
	if payload.Pod == m.podID {
		return
	}

	job, err := cronJobStore.Get(ctx, payload.Name)
	if err != nil {
		logger.Logger().Error("[CronManager] Failed to get cron job for reload",
			zap.String("name", payload.Name), zap.Error(err))
		return
	}

	switch payload.Action {
	case constant.CronReloadActionRestart:
		if job.Enabled {
			if err := m.restartLocked(payload.Name, job.Spec); err != nil {
				logger.Logger().Error("[CronManager] Failed to restart cron from reload",
					zap.String("name", payload.Name), zap.Error(err))
			}
		}
	case constant.CronReloadActionDisable:
		if err := m.disableLocked(payload.Name); err != nil {
			logger.Logger().Error("[CronManager] Failed to disable cron from reload",
				zap.String("name", payload.Name), zap.Error(err))
		}
	case constant.CronReloadActionEnable:
		if job.Enabled {
			if err := m.enableLocked(payload.Name, job.Spec); err != nil {
				logger.Logger().Error("[CronManager] Failed to enable cron from reload",
					zap.String("name", payload.Name), zap.Error(err))
			}
		}
	}
}

// publish 向 Redis pub/sub 广播 cron 变更
func (m *CronManager) publish(action, name string) {
	if m.deps.Cache == nil {
		return
	}
	payload, err := sonic.Marshal(cronReloadMsg{Action: action, Name: name, Pod: m.podID})
	if err != nil {
		logger.Logger().Error("[CronManager] Failed to marshal reload message",
			zap.String("action", action), zap.String("name", name), zap.Error(err))
		return
	}
	if err := m.deps.Cache.Publish(context.Background(), constant.CronReloadChannel, string(payload)).Err(); err != nil {
		logger.Logger().Error("[CronManager] Failed to publish reload message",
			zap.String("action", action), zap.String("name", name), zap.Error(err))
	}
}

// Restart 停旧启新（热重载），成功后广播到其他 Pod
func (m *CronManager) Restart(name, newSpec string) error {
	if err := m.restartLocked(name, newSpec); err != nil {
		return err
	}
	m.publish(constant.CronReloadActionRestart, name)
	return nil
}

func (m *CronManager) restartLocked(name, newSpec string) error {
	if err := m.lockRunning(&m.mu); err != nil {
		return err
	}
	defer m.mu.Unlock()

	entry, ok := m.entries[name]
	if !ok {
		return ierr.New(ierr.ErrDataNotExists, "cron job "+name+" not found in manager")
	}

	entry.cron.StopGracefully()
	logger.Logger().Info("[CronManager] Stopped old cron instance", zap.String("name", name))

	return m.startReplacement(name, newSpec, entry)
}

// Disable 停止指定任务（只停不启），成功后广播到其他 Pod
func (m *CronManager) Disable(name string) error {
	if err := m.disableLocked(name); err != nil {
		return err
	}
	m.publish(constant.CronReloadActionDisable, name)
	return nil
}

func (m *CronManager) disableLocked(name string) error {
	if err := m.lockRunning(&m.mu); err != nil {
		return err
	}
	defer m.mu.Unlock()

	entry, ok := m.entries[name]
	if !ok {
		return ierr.New(ierr.ErrDataNotExists, "cron job "+name+" not found in manager")
	}

	entry.cron.StopGracefully()
	logger.Logger().Info("[CronManager] Disabled cron instance", zap.String("name", name))

	return nil
}

// Enable 启用指定任务（从停用状态恢复），成功后广播到其他 Pod
func (m *CronManager) Enable(name, spec string) error {
	if err := m.enableLocked(name, spec); err != nil {
		return err
	}
	m.publish(constant.CronReloadActionEnable, name)
	return nil
}

func (m *CronManager) enableLocked(name, spec string) error {
	if err := m.lockRunning(&m.mu); err != nil {
		return err
	}
	defer m.mu.Unlock()

	entry, ok := m.entries[name]
	if !ok {
		return ierr.New(ierr.ErrDataNotExists, "cron job "+name+" not found in manager")
	}

	return m.startReplacement(name, spec, entry)
}

// startReplacement 在持写锁下安装新实例。停旧或构造期间也可能已触发 StopAll。
func (m *CronManager) startReplacement(name, spec string, entry *managedEntry) error {
	newCron := entry.factory(m.deps.DB, m.deps.PoolManager, m.deps.Cache, m.deps.ThinkRepo)
	if err := m.runCtx.Err(); err != nil {
		return err
	}
	if err := newCron.Start(spec); err != nil {
		logger.Logger().Error("[CronManager] Failed to start cron instance",
			zap.String("name", name), zap.Error(err))
		return err
	}

	m.entries[name] = &managedEntry{
		cron:    newCron,
		spec:    spec,
		factory: entry.factory,
	}

	logger.Logger().Info("[CronManager] Started cron instance", zap.String("name", name))
	return nil
}

// Trigger 手动触发指定 cron 任务。
// 任务未注册返回 ErrDataNotExists；目标正在执行（拿不到锁）返回 ErrResourceLocked。
// 触发不是配置变更，不做 pub/sub 广播；锁保证单实例执行。
func (m *CronManager) Trigger(name string) error {
	if err := m.lockRunning(m.mu.RLocker()); err != nil {
		return err
	}
	entry, ok := m.entries[name]
	// 持读锁期间调用 Trigger，避免读到 stale 实例后锁被 Restart/Disable 替换
	executed := ok && entry.cron.Trigger()
	m.mu.RUnlock()
	if !ok {
		return ierr.New(ierr.ErrDataNotExists, "cron job "+name+" not found in manager")
	}
	if !executed {
		return ierr.New(ierr.ErrResourceLocked, "cron job "+name+" is already running")
	}
	logger.Logger().Info("[CronManager] Manually triggered cron job", zap.String("name", name))
	return nil
}

// lockRunning 在排队前和取得锁后都检查停机状态。
func (m *CronManager) lockRunning(lock sync.Locker) error {
	if err := m.runCtx.Err(); err != nil {
		return err
	}
	lock.Lock()
	if err := m.runCtx.Err(); err != nil {
		lock.Unlock()
		return err
	}
	return nil
}

// StopAll 关闭热重载和手动触发入口；调用方超时不会中断已启动的清理。
func (m *CronManager) StopAll(ctx context.Context) error {
	m.stopOnce.Do(func() {
		m.cancel()
		go m.stopAll()
	})
	select {
	case <-m.stopDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *CronManager) stopAll() {
	defer close(m.stopDone)
	// 将 map 的所有权交给清理协程；锁等待和慢任务均不占用调用方的截止时间。
	m.mu.Lock()
	entries, listenerDone := m.entries, m.listenerDone
	m.entries = nil
	m.mu.Unlock()

	var wg sync.WaitGroup
	for name, entry := range entries {
		wg.Go(func() {
			entry.cron.Stop()
			logger.Logger().Info("[CronManager] Stopped cron instance", zap.String("name", name))
		})
	}
	wg.Wait()
	if listenerDone != nil {
		<-listenerDone
	}
	logger.Logger().Info("[CronManager] All cron jobs stopped")
}
