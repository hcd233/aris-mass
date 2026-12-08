package trigger_matcher_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/hcd233/aris-mass/internal/application/trigger"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/trigger/aggregate"
)

func TestStopSyncCancelsBlockedSubscriptionSetup(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	var connects atomic.Int32
	subscription := make(chan context.Context, 1)
	release := make(chan struct{})
	rc := redis.NewClient(&redis.Options{
		Addr: mr.Addr(),
		OnConnect: func(ctx context.Context, _ *redis.Conn) error {
			if connects.Add(1) == 1 {
				return nil // 预热普通连接，让版本轮询不需要再拨号。
			}
			select {
			case subscription <- ctx:
			default:
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		},
	})
	defer rc.Close()
	if err := rc.Ping(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}
	svc := trigger.NewTriggerService(newHelloRepo(), nil, rc)
	started := make(chan struct{})
	go func() {
		svc.StartSync(t.Context())
		close(started)
	}()
	defer func() { close(release); <-started; svc.StopSync() }()
	var setupCtx context.Context
	select {
	case setupCtx = <-subscription:
	case <-time.After(time.Second):
		t.Fatal("Redis subscription setup never started")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("StartSync blocked the startup hook on Redis subscription setup")
	}
	svc.StartSync(t.Context()) // 已在建立的订阅不能重复创建。
	stopped := make(chan struct{})
	go func() { svc.StopSync(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("StopSync did not finish while Redis subscription setup was blocked")
	}
	if !errors.Is(setupCtx.Err(), context.Canceled) || connects.Load() != 2 {
		t.Fatalf("after stop: setup context error = %v, connections = %d", setupCtx.Err(), connects.Load())
	}
}

func TestExpiredStartupDoesNotOwnSync(t *testing.T) {
	t.Parallel()
	type expiredStartupKey struct{}
	mr := miniredis.RunT(t)
	connected := make(chan context.Context, 2)
	rc := redis.NewClient(&redis.Options{
		Addr: mr.Addr(),
		OnConnect: func(ctx context.Context, _ *redis.Conn) error {
			connected <- ctx
			return nil
		},
	})
	defer rc.Close()
	svc := trigger.NewTriggerService(newHelloRepo(), nil, rc)
	startup, cancel := context.WithCancel(context.WithValue(t.Context(), expiredStartupKey{}, true))
	cancel()
	svc.StartSync(startup)
	svc.StartSync(t.Context())
	defer svc.StopSync()
	select {
	case ctx := <-connected:
		if ctx.Value(expiredStartupKey{}) != nil {
			t.Fatal("expired startup started Redis workers")
		}
	case <-time.After(time.Second):
		t.Fatal("valid startup did not start Redis workers")
	}
}

func TestSyncOutlivesStartupContext(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rc.Close()
	repo := newHelloRepo()
	svc := trigger.NewTriggerService(repo, nil, rc)
	if err := svc.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	svc.SetSyncIntervalForTest(10 * time.Millisecond)
	startup, cancel := context.WithCancel(t.Context())
	svc.StartSync(startup)
	defer svc.StopSync()
	cancel()
	repo.setItems([]*aggregate.Trigger{mustTrigger(2, "new", enum.TriggerActionCapture)})
	if err := mr.Set(constant.TriggerVersionKey, "1"); err != nil {
		t.Fatal(err)
	}
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	deadline := time.After(time.Second)
	for !slices.Equal(svc.Check("new"), []uint{2}) {
		select {
		case <-poll.C:
		case <-deadline:
			t.Fatal("version polling stopped when the startup context was canceled")
		}
	}
}

// listFuncRepo 让测试显式控制仓储查询何时返回。
type listFuncRepo struct {
	fakeRepo
	list func(context.Context) ([]*aggregate.Trigger, error)
}

func (r *listFuncRepo) ListAll(ctx context.Context) ([]*aggregate.Trigger, error) {
	return r.list(ctx)
}

func TestRebuildServesPreviousSnapshotWhileLoading(t *testing.T) {
	t.Parallel()
	repo := &listFuncRepo{list: newHelloRepo().ListAll}
	svc := trigger.NewTriggerService(repo, nil, nil)
	if err := svc.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	repo.list = func(context.Context) ([]*aggregate.Trigger, error) {
		close(started)
		<-release
		return []*aggregate.Trigger{mustTrigger(2, "new", enum.TriggerActionCapture)}, nil
	}
	rebuilt := make(chan error, 1)
	go func() { rebuilt <- svc.Rebuild(t.Context()) }()
	<-started
	oldOK := make(chan bool, 1)
	go func() {
		ids := svc.Check("hello new")
		oldOK <- (slices.Equal(ids, []uint{1}) &&
			slices.Equal(svc.MatchedWords(ids), []string{"hello"}) && slices.Equal(svc.DenyIDs(ids), ids))
	}()
	select {
	case ok := <-oldOK:
		if !ok {
			t.Error("previous matcher, words or actions changed before storage returned")
		}
	case <-time.After(time.Second):
		t.Error("previous rules blocked on ListAll")
	}
	close(release)
	if err := <-rebuilt; err != nil {
		t.Fatal(err)
	}
	ids := svc.Check("hello new")
	if !slices.Equal(ids, []uint{2}) || !slices.Equal(svc.MatchedWords(ids), []string{"new"}) ||
		!slices.Equal(svc.CaptureIDs(ids), ids) {
		t.Fatal("new matcher, words or actions were not published")
	}
}

func TestSyncWithNilCachePreservesLocalRules(t *testing.T) {
	t.Parallel()
	svc := trigger.NewTriggerService(newHelloRepo(), nil, nil)
	svc.StartSync(t.Context())
	defer svc.StopSync()
	if err := svc.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ids := svc.Check("hello"); !slices.Equal(ids, []uint{1}) {
		t.Fatalf("local matching without cache: %v", ids)
	}
}

func TestQueuedRebuildCanBeCanceled(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	repo := &listFuncRepo{list: func(context.Context) ([]*aggregate.Trigger, error) {
		entered <- struct{}{}
		<-release
		return nil, nil
	}}
	svc := trigger.NewTriggerService(repo, nil, nil)
	done := make(chan error, 1)
	go func() { done <- svc.Rebuild(t.Context()) }()
	<-entered
	defer func() { close(release); <-done }()
	ctx, cancel := context.WithCancel(t.Context())
	queued := make(chan error, 1)
	go func() { queued <- svc.Rebuild(ctx) }()
	cancel()
	select {
	case <-entered:
		t.Fatal("concurrent rebuild entered storage")
	case err := <-queued:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("queued rebuild: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled rebuild still waiting behind unrelated storage query")
	}
}

func TestStopSyncJoinsCanceledQuery(t *testing.T) {
	t.Parallel()
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rc.Close()
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	repo := &listFuncRepo{list: func(ctx context.Context) ([]*aggregate.Trigger, error) {
		started <- ctx
		<-release
		return nil, ctx.Err()
	}}
	svc := trigger.NewTriggerService(repo, nil, rc)
	svc.SetSyncIntervalForTest(10 * time.Millisecond)
	svc.StartSync(t.Context())
	defer svc.StopSync()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var queryCtx context.Context
	select {
	case queryCtx = <-started:
	case <-time.After(time.Second):
		t.Fatal("background rebuild never started")
	}
	stopped := make(chan struct{})
	go func() {
		svc.StopSync()
		close(stopped)
	}()
	select {
	case <-queryCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("StopSync did not cancel the active storage query")
	}
	select {
	case <-stopped:
		t.Fatal("StopSync returned before the canceled query finished")
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("StopSync did not return after the storage query finished")
	}
}
