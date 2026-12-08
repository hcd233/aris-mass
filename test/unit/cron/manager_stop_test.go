package cron_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	cronmgmtport "github.com/hcd233/aris-mass/internal/application/cronmgmt/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/cron"
	"github.com/hcd233/aris-mass/internal/domain/conversation"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type blockingCron struct {
	mockCron
	entered chan struct{}
	release chan struct{}
}

func (c *blockingCron) Stop() {
	c.entered <- struct{}{}
	<-c.release
}

func TestCronManagerStopRejectsReloadAndTrigger(t *testing.T) {
	t.Parallel()
	m := cron.NewCronManager(cron.CronDeps{})
	c := &blockingCron{mockCron: mockCron{triggerResult: true}, entered: make(chan struct{}, 1), release: make(chan struct{})}
	replacement := &mockCron{triggerResult: true}
	m.Register("job", c, "", func(*gorm.DB, *pool.PoolManager, *redis.Client, conversation.ThinkExtractRepository) cron.Cron {
		return replacement
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- m.StopAll(ctx) }()
	<-c.entered
	cancel()
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked StopAll: %v", err)
	}
	defer close(c.release)
	if err := m.Trigger("job"); err == nil {
		t.Error("manual trigger admitted after stop")
	}
	if err := m.Restart("job", ""); err == nil {
		t.Error("restart admitted after stop")
	}
	if err := m.Enable("job", ""); err == nil || replacement.started {
		t.Errorf("enable admitted after stop: %v, replacement started: %t", err, replacement.started)
	}
}

func TestCronManagerStopSignalsEverySchedule(t *testing.T) {
	t.Parallel()
	m := cron.NewCronManager(cron.CronDeps{})
	entered, release := make(chan struct{}, 2), make(chan struct{})
	for _, name := range []string{"first", "second"} {
		m.Register(name, &blockingCron{entered: entered, release: release}, "", nil)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- m.StopAll(t.Context()) }()
	defer func() {
		close(release)
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	}()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("one slow cron kept another schedule running")
		}
	}
}

func TestCronManagerStopDeadlineDuringReload(t *testing.T) {
	t.Parallel()
	m := cron.NewCronManager(cron.CronDeps{})
	entered, release := make(chan struct{}), make(chan struct{})
	replacement := &mockCron{}
	m.Register("job", &mockCron{}, "", func(*gorm.DB, *pool.PoolManager, *redis.Client, conversation.ThinkExtractRepository) cron.Cron {
		close(entered)
		<-release
		return replacement
	})
	reloaded := make(chan error, 1)
	go func() { reloaded <- m.Restart("job", "") }()
	<-entered
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- m.StopAll(ctx) }()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("blocked reload did not exhaust stop budget: %v", err)
		}
	case <-time.After(time.Second):
		t.Error("reload lock prevented StopAll from observing its deadline")
	}
	close(release)
	if err := <-reloaded; err == nil || replacement.started {
		t.Errorf("blocked reload started a new schedule after stop: %v, started: %t", err, replacement.started)
	}
}

type reloadStore struct {
	cron.CronJobStore
	entered chan context.Context
	release chan struct{}
}

func (s *reloadStore) Get(ctx context.Context, _ string) (*cronmgmtport.CronJobView, error) {
	s.entered <- ctx
	select {
	case <-ctx.Done():
	case <-s.release:
	}
	return nil, context.Canceled
}

func TestCronManagerStopCancelsReloadListener(t *testing.T) { //nolint:paralleltest // cron job store is package-wide
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	store := &reloadStore{entered: make(chan context.Context, 1), release: make(chan struct{})}
	cron.SetCronStores(store, nil)
	defer cron.SetCronStores(nil, nil)
	defer close(store.release)
	m := cron.NewCronManager(cron.CronDeps{Cache: client})
	m.StartListener(t.Context())
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for server.Publish(constant.CronReloadChannel, `{"action":"restart","name":"job","pod":"peer"}`) == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("reload listener did not subscribe")
		case <-time.After(time.Millisecond):
		}
	}
	var queryCtx context.Context
	select {
	case queryCtx = <-store.entered:
	case <-ctx.Done():
		t.Fatal("reload did not start its storage query")
	}
	if err := m.StopAll(ctx); err != nil {
		t.Fatal(err)
	}
	if queryCtx.Err() == nil {
		t.Fatal("StopAll returned before canceling the active query")
	}
	// Close 关闭本地连接；Redis 服务端消费 EOF 后才会移除订阅。
	for server.Publish(constant.CronReloadChannel, "{}") != 0 {
		select {
		case <-ctx.Done():
			t.Fatal("subscription still connected after StopAll")
		case <-time.After(time.Millisecond):
		}
	}
}
