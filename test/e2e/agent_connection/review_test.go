package agentconnection_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	agentport "github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	"github.com/hcd233/aris-mass/internal/application/apikey/port"
	"github.com/hcd233/aris-mass/internal/bootstrap/modules"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/redis/go-redis/v9"
)

// 真实 HTTP 长轮询已经通过鉴权，管理员再吊销所有者的密钥。
//
//nolint:paralleltest // HTTP 测试签名器会短暂更新进程级配置。
func TestAgentPollRevoked(t *testing.T) {
	client := agentRedis(t)
	a := newAgentHTTP(t, client)
	raw, err := os.ReadFile("fixtures/requests/register.json")
	if err != nil {
		t.Fatal(err)
	}
	reg := agentSuccess[wire.RegisterResult](t, a.cli(t, "/register", raw))
	page := catalogFixture(t)
	page.BaseRevision = 0
	agentSuccess[wire.ReportResult](t, a.cli(t, "/report", agentJSON(t, page)))
	poll := wire.PollInput{BootID: page.BootID, PollID: uuid.NewString(), Capacity: 1, ActiveTaskIDs: []string{}}
	receipt := dispatchPrefix + "poll:" + reg.MachineID + ":" + page.BootID + ":" + poll.PollID
	in := sendFixture(t)
	in.MachineID = reg.MachineID
	in.Text = "in-flight-private-question"
	store := cache.NewAgentStore(client)
	var once sync.Once
	client.AddHook(afterRedisCommand(func(ctx context.Context, cmd redis.Cmder, _ redis.ProcessHook) error {
		if cmd.Name() != "evalsha" && cmd.Name() != "eval" {
			return nil
		}
		result, ok := cmd.(*redis.Cmd)
		if !ok {
			return nil
		}
		out, err := result.StringSlice()
		if err != nil {
			return err
		}
		if len(out) == 0 || out[0] != "wait" {
			return nil
		}
		once.Do(func() {
			if client.Exists(ctx, receipt).Val() == 0 {
				t.Error("未进入长轮询")
			}
			revoke := modules.NewRevokeAPIKeyHandler(repository.NewAPIKeyRepository(a.db), client)
			cmd := port.RevokeAPIKeyCommand{KeyID: 1, RequesterID: 2, RequesterPermission: enum.PermissionAdmin}
			if err := revoke.Handle(ctx, cmd); err != nil {
				t.Error(err)
			}
			if _, err := store.Submit(ctx, agentport.Actor{UserID: 1}, in); err != nil {
				t.Error(err)
			}
		})
		return nil
	}))
	resp := a.cli(t, "/poll", agentJSON(t, poll))
	body := agentRejected(t, resp, http.StatusOK, 10002)
	if bytes.Contains(body, []byte(in.Text)) {
		t.Fatal("撤权后仍返回正文")
	}
	if state := client.HGet(t.Context(), dispatchPrefix+"task:"+in.TaskID, "state").Val(); state != "queued" {
		t.Fatalf("不应交付，实际状态 %s", state)
	}
}

func TestAgentSnapshotReuse(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	prior := f.machine(t).Harnesses[0].CatalogID
	f.publish(t)
	if f.machine(t).Harnesses[0].CatalogID != prior {
		t.Fatal("相同内容不应切换可见清单")
	}
	// 多页只修改第一页，最后一页不变也必须更新。
	publish := func(path string) string {
		t.Helper()
		f.catalog.Generation++
		for i := range 2 {
			p := f.catalog
			p.Part, p.Parts = i, 2
			if i == 0 {
				p.Workspaces[0].Path = path
				p.Sessions = []wire.Session{}
			} else {
				p.Workspaces = []wire.Workspace{}
			}
			if result, err := f.store.Report(t.Context(), f.device, p); err != nil || result.Committed != (i == 1) {
				t.Fatal(result, err)
			}
		}
		return f.machine(t).Harnesses[0].CatalogID
	}
	id := publish("/first")
	if id == prior || publish("/first") != id {
		t.Fatal("多页清单版本与内容不一致")
	}
	second := publish("/second")
	if second == id {
		t.Fatal("第一页的变化未发布")
	}
	f.catalog.Version = "2"
	if publish("/second") == second || f.machine(t).Harnesses[0].Version != "2" {
		t.Fatal("版本元数据未更新")
	}
}

// 滚动升级期间，旧副本不认识新版的摘要字段，也可能接手分页上报。
func TestAgentRollingCatalog(t *testing.T) {
	t.Parallel()
	t.Run("旧副本换版不能复用原指纹", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		h := f.machine(t).Harnesses[0]
		machine := dispatchPrefix + "machine:" + f.device.MachineID
		other := dispatchPrefix + "catalog:" + f.device.MachineID + ":codex:" + uuid.NewString()
		if err := f.client.HSet(ctx, other, "page:0", "old replica").Err(); err != nil {
			t.Fatal(err)
		}
		if err := f.client.HSet(ctx, machine, "codex:catalog", other).Err(); err != nil {
			t.Fatal(err)
		}
		f.publish(t)
		if current := f.machine(t).Harnesses[0]; current.CatalogID == h.CatalogID {
			t.Fatal("复用了不属于当前指针的旧摘要")
		}
	})
	t.Run("旧副本发布后仍标记过期的清单不可直接复用", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		// 旧副本发布会写入 ready 和内容指纹，但不认识新批次的 stale 标记。
		machine := dispatchPrefix + "machine:" + f.device.MachineID
		if err := f.client.HSet(ctx, machine, "codex:stale", 1).Err(); err != nil {
			t.Fatal(err)
		}
		query := wire.CatalogQuery{
			MachineID: f.device.MachineID,
			Harness:   "codex",
			CatalogID: f.machine(t).Harnesses[0].CatalogID,
		}
		if _, err := f.store.Catalog(ctx, f.owner, query); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("重报前不得读取过期清单", err)
		}
		if out, err := f.store.Report(ctx, f.device, f.catalog); !errors.Is(err, ierr.ErrResourceLocked) || out.Committed {
			t.Fatal("无完整暂存页时应要求重扫", out, err)
		}
		f.publish(t)
		query.CatalogID = f.machine(t).Harnesses[0].CatalogID
		if page, err := f.store.Catalog(ctx, f.owner, query); err != nil || len(page.Sessions) != len(f.catalog.Sessions) {
			t.Fatal("重报成功后清单仍不可读", err)
		}
	})
	t.Run("过期目录心跳修订后不得确认旧代次", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		f.submit(t, f.send)
		f.db.HSet(dispatchPrefix+"machine:"+f.device.MachineID, "codex:stale", "1")
		got, err := f.store.Poll(ctx, f.device, f.pollInput(1))
		if err != nil || got.Task != nil || got.CatalogRevisions["codex"] != 13 {
			t.Fatal("过期目录应拒绝领取并触发重报", got, err)
		}
		if _, err := f.store.Report(ctx, f.device, f.catalog); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("心跳修订后仍接受旧基线", err)
		}
		f.catalog.BaseRevision = got.CatalogRevisions["codex"]
		f.publish(t)
		f.visible(t)
	})
	t.Run("旧副本换批未写过期标记也不能读取上一批次", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		old := f.visible(t)
		q := wire.CatalogQuery{MachineID: f.device.MachineID, Harness: "codex", CatalogID: old.CatalogID}
		machine := dispatchPrefix + "machine:" + f.device.MachineID
		// 804815e7 换批只重置代次和状态，保留原指针、内容摘要，不写 stale。
		f.reg.BootID = uuid.NewString()
		f.catalog.BootID = f.reg.BootID
		f.db.HSet(machine, "boot", f.reg.BootID, "codex:status", "degraded")
		for _, field := range []string{"codex:generation", "codex:committed", "codex:digest"} {
			f.db.HDel(machine, field)
		}
		checkOld := func() {
			t.Helper()
			if _, err := f.store.Catalog(ctx, f.owner, q); !errors.Is(err, ierr.ErrResourceLocked) {
				t.Error("旧目录跨批次可读", err)
			}
		}
		checkOld()
		degraded := f.catalog
		degraded.Status, degraded.Workspaces, degraded.Sessions = "degraded", []wire.Workspace{}, []wire.Session{}
		if _, err := f.store.Report(ctx, f.device, degraded); err != nil {
			t.Fatal(err)
		}
		checkOld()
		f.publish(t)
		// 旧副本也能在当前批次完整发布，但没有新版的目录批次字段。
		f.db.HDel(machine, "codex:catalogBoot")
		current := f.visible(t)
		if current.CatalogID == old.CatalogID {
			t.Fatal("新批次复用了上一批次的目录")
		}
		degraded.Generation = f.catalog.Generation + 1
		if _, err := f.store.Report(ctx, f.device, degraded); err != nil {
			t.Fatal(err)
		}
		if got := f.visible(t); got.CatalogID != current.CatalogID {
			t.Fatal("同批次降级丢失完整目录")
		}
	})
	t.Run("旧副本发布丢回执后同代重试恢复可读性", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		// 804815e7 发布后仍保留暂存页。复制真实暂存，模拟旧副本发布后遗留的状态。
		stage := dispatchPrefix + "stage:" + f.device.MachineID + ":codex"
		f.afterReply(t, "ok", func() {
			if n, err := f.client.Copy(ctx, stage, stage+":old", 0, false).Result(); err != nil || n != 1 {
				t.Fatal(n, err)
			}
		})
		f.catalog.Sessions[0].Title = "旧副本发布"
		f.publish(t)
		if err := f.client.Rename(ctx, stage+":old", stage).Err(); err != nil {
			t.Fatal(err)
		}
		machine := dispatchPrefix + "machine:" + f.device.MachineID
		f.db.HSet(machine, "codex:stale", "1")
		f.db.HDel(machine, "codex:catalogBoot")
		if f.machine(t).Harnesses[0].Status == "ready" {
			t.Error("不可读的目录仍对外宣称就绪")
		}
		create := f.send
		create.TaskID, create.Action, create.SessionID = uuid.NewString(), "create", ""
		if _, err := f.store.Submit(ctx, f.owner, create); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Error("过期目录仍可提交", err)
		}
		bad := f.catalog
		bad.Version = "changed"
		if _, err := f.store.Report(ctx, f.device, bad); !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatal("同代重试未核对摘要", err)
		}
		if out, err := f.store.Report(ctx, f.device, f.catalog); err != nil || !out.Committed {
			t.Fatal(out, err)
		}
		got := f.visible(t)
		if len(got.Sessions) != 1 || got.Sessions[0].Title != "旧副本发布" || f.db.Exists(stage) {
			t.Fatal("同代重试后目录不完整或未回收暂存")
		}
		if _, err := f.store.Report(ctx, f.device, f.catalog); err != nil || f.visible(t).CatalogID != got.CatalogID {
			t.Fatal("再次重试更换了已发布版本", err)
		}
		f.deliver(t, create)
	})
	t.Run("旧副本暂存第一页后新版可继续", func(t *testing.T) {
		t.Parallel()
		f := newDispatch(t)
		ctx := t.Context()
		first := f.catalog
		first.Generation++
		first.Parts, first.Sessions = 2, []wire.Session{}
		if _, err := f.store.Report(ctx, f.device, first); err != nil {
			t.Fatal(err)
		}
		stage := dispatchPrefix + "stage:" + f.device.MachineID + ":codex"
		meta := first
		meta.Workspaces, meta.Sessions = nil, nil
		if err := f.client.HSet(ctx, stage, "meta", agentJSON(t, meta)).Err(); err != nil {
			t.Fatal(err)
		}
		if err := f.client.HDel(ctx, stage, "content").Err(); err != nil {
			t.Fatal(err)
		}
		last := first
		last.Part, last.Workspaces, last.Sessions = 1, []wire.Workspace{}, f.catalog.Sessions
		if result, err := f.store.Report(ctx, f.device, last); err != nil || !result.Committed {
			t.Fatal("旧暂存头与新版不兼容", err)
		}
	})
}

func TestAgentMachineLimits(t *testing.T) {
	t.Parallel()
	f := newDispatch(t)
	ctx := t.Context()
	device := f.device
	for i := 1; i < 64; i++ {
		device.MachineID = fmt.Sprintf("%064x", i)
		if _, err := f.store.Register(ctx, device, f.reg); err != nil {
			t.Fatal(err)
		}
	}
	device.MachineID = fmt.Sprintf("%064x", 64)
	if _, err := f.store.Register(ctx, device, f.reg); !errors.Is(err, ierr.ErrTooManyRequests) {
		t.Fatalf("未限制新设备：%v", err)
	}
	if _, err := f.store.Register(ctx, f.device, f.reg); err != nil {
		t.Fatal("不应阻止已登记设备心跳", err)
	}
	if err := f.client.ScriptFlush(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	list, err := f.store.Machines(ctx, f.owner)
	if err != nil || len(list.Machines) != 64 {
		t.Fatal("脚本冷启动时设备缺失", len(list.Machines), err)
	}
	old := fmt.Sprintf("%064x", 1)
	if err := f.client.Del(ctx, dispatchPrefix+"machine:"+old).Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.client.ZAdd(ctx, dispatchPrefix+"machines", redis.Z{Member: old, Score: float64(time.Now().Add(-8 * 24 * time.Hour).UnixMilli())}).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Register(ctx, device, f.reg); err != nil {
		t.Fatal("过期设备未释放名额", err)
	}
}
