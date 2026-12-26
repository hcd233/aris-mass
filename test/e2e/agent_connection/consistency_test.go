package agentconnection_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/redis/go-redis/v9"
)

// 在两次 Redis 脚本之间插入一次并发操作，精确覆盖终态补丁和目录发布的二次确认。
func (f *dispatchFixture) afterReply(t *testing.T, tag string, run func()) {
	t.Helper()
	var called atomic.Bool
	f.client.AddHook(afterRedisCommand(func(_ context.Context, cmd redis.Cmder, _ redis.ProcessHook) error {
		result, ok := cmd.(*redis.Cmd)
		if !ok || (cmd.Name() != "evalsha" && cmd.Name() != "eval") {
			return nil
		}
		out, err := result.StringSlice()
		if err == nil && len(out) > 0 && out[0] == tag && !called.Swap(true) {
			run()
		}
		return err
	}))
	t.Cleanup(func() {
		if !called.Load() {
			t.Errorf("未观察到预期的 Redis 脚本返回 %q", tag)
		}
	})
}

func TestAgentWriteRevoked(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"ok", "patch"} {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			f := newDispatch(t)
			ctx := t.Context()
			f.deliver(t, f.send)
			previous := f.machine(t).Harnesses[0].CatalogID
			active := dispatchPrefix + "active:" + f.device.MachineID
			before := f.client.ZScore(ctx, active, f.send.TaskID).Val()
			f.afterReply(t, tag, func() {
				marker := fmt.Sprintf(constant.AgentRevokedKeyTemplate, f.device.UserID, f.device.APIKeyID)
				if err := f.client.Set(ctx, marker, 1, constant.AgentRevokedTTL).Err(); err != nil {
					t.Fatal(err)
				}
			})
			f.catalog.Generation++
			f.catalog.Sessions[0].Title = "禁止发布"
			event := eventFixture(t)
			if tag == "ok" {
				if _, err := f.store.Report(ctx, f.device, f.catalog); !errors.Is(err, ierr.ErrNoPermission) {
					t.Errorf("撤权后仍发布目录 %v", err)
				}
			}
			if _, err := f.store.Append(ctx, f.device, event); !errors.Is(err, ierr.ErrNoPermission) {
				t.Errorf("撤权后仍提交终态 %v", err)
			}
			if _, err := f.store.Register(ctx, f.device, f.reg); !errors.Is(err, ierr.ErrNoPermission) {
				t.Errorf("撤权后仍能注册 %v", err)
			}
			if _, err := f.store.Report(ctx, f.device, f.catalog); !errors.Is(err, ierr.ErrNoPermission) {
				t.Errorf("撤权后仍能上报 %v", err)
			}
			if got := f.machine(t); got.Harnesses[0].CatalogID != previous || len(got.ActiveTasks) != 1 || got.ActiveTasks[0].LastSeq != 0 || got.ActiveTasks[0].State != "running" || f.client.ZScore(ctx, active, f.send.TaskID).Val() != before {
				t.Fatalf("目录、终态或租期被修改 %+v", got)
			}
		})
	}
}

func TestAgentDrainReceipt(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	ctx := t.Context()
	p := f.pollInput(1)
	f.submit(t, f.send)
	f.poll(t, p)
	raw := agentJSON(t, p)
	var receipt wire.PollInput
	if err := sonic.Unmarshal(append(raw[:len(raw)-1], []byte(`,"receiptOnly":true}`)...), &receipt); err != nil {
		t.Fatal(err)
	}
	if got := f.poll(t, receipt); got.Task == nil || got.Task.TaskID != f.send.TaskID {
		t.Fatal("原回执应保留仍有效的派单", got)
	}
	key := dispatchPrefix + "poll:" + f.device.MachineID + ":" + p.BootID + ":" + p.PollID
	if n, err := f.client.PExpire(ctx, key, 0).Result(); err != nil || !n {
		t.Fatal("回执过期失败", n, err)
	}
	next := f.send
	next.TaskID, next.Action, next.SessionID = uuid.NewString(), "create", ""
	f.submit(t, next)
	for _, in := range []wire.PollInput{receipt, p} {
		if got := f.poll(t, in); got.Task != nil {
			t.Fatal("回执过期后旧轮询不应领取新任务", got)
		}
	}
	if got := f.poll(t, f.pollInput(1)); got.Task == nil || got.Task.TaskID != next.TaskID {
		t.Fatal("新轮询未能领取第二个任务", got)
	}
}

func TestAgentStaleCatalogSignal(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	ctx := t.Context()
	if err := f.client.HSet(ctx, dispatchPrefix+"machine:"+f.device.MachineID, "codex:stale", 1).Err(); err != nil {
		t.Fatal(err)
	}
	if got := f.machine(t).Harnesses[0].Status; got != "degraded" {
		t.Errorf("过期目录仍显示 %q", got)
	}
	if _, err := f.store.Submit(ctx, f.owner, f.send); !errors.Is(err, ierr.ErrResourceLocked) {
		t.Errorf("过期目录仍能接单 %v", err)
	}
	for range 2 {
		got, err := f.store.Poll(ctx, f.device, f.pollInput(0))
		if err != nil || got.CatalogRevisions["codex"] != 13 {
			t.Fatal("应只触发一次重报", got, err)
		}
	}
}

func TestAgentCatalogReclamation(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	ctx := t.Context()
	for i := range 6 {
		f.catalog.Sessions[0].Title = fmt.Sprintf("标题 %d", i)
		f.publish(t)
	}
	if keys, err := f.client.Keys(ctx, dispatchPrefix+"catalog:*").Result(); err != nil || len(keys) != 1 {
		t.Errorf("应仅保留当前目录，实际 %v %v", keys, err)
	}
	if keys, err := f.client.Keys(ctx, dispatchPrefix+"stage:*").Result(); err != nil || len(keys) != 0 {
		t.Errorf("成功发布后应清理暂存，实际 %v %v", keys, err)
	}
}

func TestAgentCatalogLastPageRace(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	f.catalog.Sessions[0].Title = "并发提交"
	f.afterReply(t, "ok", func() {
		if out, err := f.store.Report(t.Context(), f.device, f.catalog); err != nil || !out.Committed {
			t.Fatal(out, err)
		}
	})
	f.publish(t)
}
