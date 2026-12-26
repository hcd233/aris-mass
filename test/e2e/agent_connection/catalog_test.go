package agentconnection_test

import (
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/application/agentconnection/port"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
)

func catalogFixture(t *testing.T) wire.ReportInput {
	t.Helper()
	raw, err := os.ReadFile("fixtures/requests/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var in wire.ReportInput
	if err := sonic.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestAgentCatalog(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	client := agentRedis(t)
	var store port.Store = cache.NewAgentStore(client)
	actor := port.Actor{UserID: 1, APIKeyID: 1, MachineID: strings.Repeat("c", 64)}
	owner := port.Actor{UserID: 1}
	other := port.Actor{UserID: 2}
	key := "aris:agent:{u:1}:machine:" + actor.MachineID
	set := func(field string, v int64) {
		t.Helper()
		if err := client.HSet(ctx, key, field, v).Err(); err != nil {
			t.Fatal(err)
		}
	}
	fixture := catalogFixture(t)
	reg := wire.RegisterInput{BootID: fixture.BootID, Name: "demo", OS: "darwin", Arch: "arm64", Version: "1", ProtocolVersion: 1}
	conflict := func(err error) {
		t.Helper()
		if !errors.Is(err, ierr.ErrResourceLocked) {
			t.Fatalf("want conflict, got %v", err)
		}
	}
	for range 2 {
		r, err := store.Register(ctx, actor, reg)
		if err != nil || r.MachineID != actor.MachineID || r.OfflineSeconds != 60 || r.HeartbeatSeconds != 15 {
			t.Fatal(r, err)
		}
	}
	next := reg
	next.BootID = uuid.NewString()
	_, err := store.Register(ctx, actor, next)
	conflict(err)
	wrong := actor
	wrong.APIKeyID++
	if _, err = store.Register(ctx, wrong, reg); err == nil {
		t.Fatal("key rebound")
	}
	set("codex:revision", 12)
	if _, err = store.Report(ctx, wrong, fixture); err == nil {
		t.Fatal("wrong key accepted")
	}
	report := func(in wire.ReportInput, committed bool) {
		t.Helper()
		out, err := store.Report(ctx, actor, in)
		if err != nil || out.Committed != committed || out.NextPart != in.Part+1 || out.Generation != in.Generation {
			t.Fatal(out, err)
		}
	}
	harness := func() wire.Harness {
		t.Helper()
		list, err := store.Machines(ctx, owner)
		if err != nil || len(list.Machines) != 1 || !list.Machines[0].Online {
			t.Fatal(list, err)
		}
		for _, h := range list.Machines[0].Harnesses {
			if h.Harness == "codex" {
				return h
			}
		}
		t.Fatal("missing harness")
		return wire.Harness{}
	}
	report(fixture, true)
	old := wire.CatalogQuery{MachineID: actor.MachineID, Harness: "codex", CatalogID: harness().CatalogID}
	malformed := old
	malformed.MachineID = "wrong"
	if _, err = store.Catalog(ctx, owner, malformed); !errors.Is(err, ierr.ErrBadRequest) {
		t.Fatal(err)
	}
	if _, err = store.Catalog(ctx, other, old); !errors.Is(err, ierr.ErrDataNotExists) {
		t.Fatal(err)
	}
	if list, err := store.Machines(ctx, other); err != nil || len(list.Machines) != 0 {
		t.Fatal(list, err)
	}
	first := fixture
	first.Generation++
	first.Parts = 2
	first.Workspaces = []wire.Workspace{}
	last := first
	last.Part = 1
	last.Workspaces = fixture.Workspaces
	last.Sessions = []wire.Session{}
	_, err = store.Report(ctx, actor, last)
	conflict(err)
	report(first, false)
	report(first, false)
	bad := first
	bad.Sessions = []wire.Session{}
	_, err = store.Report(ctx, actor, bad)
	conflict(err)
	set("codex:revision", 13)
	_, err = store.Report(ctx, actor, last)
	conflict(err)
	if h := harness(); h.CatalogID != old.CatalogID {
		t.Fatal(h)
	}
	first.Generation++
	first.BaseRevision++
	last.Generation++
	last.BaseRevision++
	report(first, false)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			out, err := store.Report(ctx, actor, last)
			if err != nil || !out.Committed || out.NextPart != 2 {
				t.Errorf("concurrent retry: %v %v", out, err)
			}
		})
	}
	wg.Wait()
	published := harness().CatalogID
	report(last, true)
	if harness().CatalogID != published {
		t.Fatal("retry changed visible version")
	}
	prefix := dispatchPrefix + "catalog:" + actor.MachineID + ":codex:"
	if keys, err := client.Keys(ctx, prefix+"*").Result(); err != nil || len(keys) != 1 || keys[0] != prefix+published {
		t.Fatalf("并发重试后只应保留发布的版本 %v %v", keys, err)
	}
	_, err = store.Catalog(ctx, owner, old)
	conflict(err)
	current := harness()
	old.CatalogID = current.CatalogID
	if p, err := store.Catalog(ctx, owner, old); err != nil || len(p.Sessions) != 1 || p.Parts != 2 {
		t.Fatal(p, err)
	}
	pi := fixture
	pi.Harness = "pi"
	pi.BaseRevision = 0
	report(pi, true)
	degraded := first
	degraded.Generation++
	degraded.Status = "degraded"
	degraded.Sessions = []wire.Session{}
	degraded.Parts = 1
	report(degraded, true)
	if h := harness(); h.Status != "degraded" || h.SessionCount != 1 || h.CatalogID != current.CatalogID {
		t.Fatal(h)
	}
	invalid := []func(*wire.ReportInput){
		func(in *wire.ReportInput) { in.Sessions = append(in.Sessions, in.Sessions[0]) },
		func(in *wire.ReportInput) { in.Workspaces = []wire.Workspace{} },
		func(in *wire.ReportInput) { in.Capabilities = []string{"unknown"} },
		func(in *wire.ReportInput) { in.Parts = 129 },
		func(in *wire.ReportInput) { in.Workspaces[0].Path = strings.Repeat("x", 256*1024) },
	}
	for i, mutate := range invalid {
		in := catalogFixture(t)
		in.BaseRevision = 13
		in.Generation = int64(i + 10)
		mutate(&in)
		if out, err := store.Report(ctx, actor, in); err == nil || out.Committed {
			t.Fatal(i, out, err)
		}
	}
	large := fixture
	large.BaseRevision = 13
	large.Generation = 20
	large.Parts = 80
	large.Sessions = []wire.Session{}
	for i := range large.Parts {
		large.Part = i
		large.Workspaces = []wire.Workspace{{WorkspaceID: strings.Repeat("e", 64), Path: strings.Repeat("x", 240*1024)}}
		out, err := store.Report(ctx, actor, large)
		if err != nil {
			if i != 68 || !errors.Is(err, ierr.ErrBadRequest) {
				t.Fatal(i, err)
			}
			break
		}
		if i >= 68 || out.Committed {
			t.Fatal("oversize accepted")
		}
	}
	if h := harness(); h.CatalogID != current.CatalogID {
		t.Fatal(h)
	}
	set("seen", 1)
	if _, err = store.Register(ctx, actor, next); err != nil {
		t.Fatal(err)
	}
	if h := harness(); h.Status == "ready" || h.CatalogID != current.CatalogID {
		t.Fatal(h)
	}
	list, err := store.Machines(ctx, owner)
	if err != nil || len(list.Machines[0].Harnesses) != 2 {
		t.Fatal(list, err)
	}
	for _, h := range list.Machines[0].Harnesses {
		if h.Status == "ready" || h.SessionCount != 1 {
			t.Fatal(h)
		}
	}
	_, err = store.Report(ctx, actor, last)
	conflict(err)
	set("seen", 1)
	_, err = store.Register(ctx, actor, reg)
	conflict(err)
	if _, err = store.Register(ctx, actor, next); err != nil {
		t.Fatal(err)
	}
	empty := degraded
	empty.BootID = next.BootID
	empty.Status = "ready"
	empty.Generation = 1
	report(empty, true)
	if h := harness(); h.SessionCount != 0 || h.Parts != 1 || h.Status != "ready" {
		t.Fatal(h)
	}
	stale := empty
	stale.Generation = 2
	stale.Parts = 2
	report(stale, false)
	newer := stale
	newer.Generation++
	report(newer, false)
	stale.Part = 1
	_, err = store.Report(ctx, actor, stale)
	conflict(err)
	newer.Part = 1
	report(newer, true)
	if ttl := client.TTL(ctx, key).Val(); ttl < 6*24*time.Hour {
		t.Fatal(ttl)
	}
	if err = client.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if list, err := store.Machines(ctx, owner); err != nil || len(list.Machines) != 0 || client.ZCard(ctx, "aris:agent:{u:1}:machines").Val() != 0 {
		t.Fatal(list, err)
	}
}
