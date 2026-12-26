package audit_repo

import (
	"math"
	"testing"
	"time"

	cronquery "github.com/hcd233/aris-mass/internal/application/cronaudit/query"
	demoquery "github.com/hcd233/aris-mass/internal/application/demoaccessaudit/query"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"github.com/hcd233/aris-mass/test/unit/sqlitetest"
)

func TestModelAuditKeywordRespectsAPIKeyScope(t *testing.T) {
	t.Parallel()
	db := sqlitetest.OpenPrivateMemoryDB(t)
	if err := db.AutoMigrate(&dbmodel.ModelCallAudit{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	seed := []dbmodel.ModelCallAudit{
		{APIKeyID: 1, TraceID: "trace_a", ModelID: "first", CreatedAt: now},
		{APIKeyID: 1, ModelID: "model_a", CreatedAt: now.Add(time.Minute)},
		{APIKeyID: 1, ModelID: "modelXa"},
		{APIKeyID: 2, ModelID: "other_a"},
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	var param model.CommonParam
	param.Query, param.SortField, param.Sort = "_a", "created_at", enum.SortDesc
	repo := repository.NewAuditRepository(db, nil)
	rows, page, err := repo.ListByAPIKeyIDs(
		t.Context(), []uint{1}, param, time.Time{}, time.Time{}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || len(rows) != 2 || rows[0].ModelID() != "model_a" || rows[1].ModelID() != "first" {
		t.Fatalf("expected two scoped matches, newest first, got %+v and %+v", page, rows)
	}
}

func TestCronAuditKeywordMatchesNameOrTrace(t *testing.T) {
	t.Parallel()
	db := sqlitetest.OpenPrivateMemoryDB(t)
	if err := db.AutoMigrate(&dbmodel.CronCallAudit{}); err != nil {
		t.Fatal(err)
	}
	seed := []dbmodel.CronCallAudit{
		{CronName: "z%job"},
		{CronName: "alpha", TraceID: "run%job"},
		{CronName: "other-job"},
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	h := cronquery.NewListCronCallAuditsHandler(repository.NewCronCallAuditRepository(db, nil))
	var param model.CommonParam
	param.Query, param.SortField, param.Sort = "%job", "cron_name", enum.SortAsc
	rows, page, err := h.Handle(t.Context(), param, time.Time{}, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || len(rows) != 2 || rows[0].CronName != "alpha" || rows[1].CronName != "z%job" {
		t.Fatalf("expected two literal matches in name order, got %+v and %+v", page, rows)
	}
}

func TestDemoAuditKeywordBeforePagination(t *testing.T) {
	t.Parallel()
	db := sqlitetest.OpenPrivateMemoryDB(t)
	if err := db.AutoMigrate(&dbmodel.DemoAccessAudit{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	current := dbmodel.BaseModel{CreatedAt: now}
	seed := []dbmodel.DemoAccessAudit{
		{BaseModel: current, Module: "audit", Path: "/v1/192.0.2"},
		{BaseModel: current, Module: "audit", IP: "192.0.2.4"},
		{BaseModel: current, Module: "audit", Path: "/v1/%_"},
		{BaseModel: current, Module: "audit", UserAgent: "192.0.2"},
		{BaseModel: current, Module: "other", IP: "192.0.2.5"},
		{BaseModel: dbmodel.BaseModel{CreatedAt: now.Add(-time.Hour)}, Module: "audit", IP: "192.0.2.6"},
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	h := demoquery.NewListDemoAccessAuditsHandler(repository.NewDemoAccessAuditRepository(db))
	for _, tc := range []struct {
		query  string
		page   int
		total  int64
		wantID uint
	}{
		{query: "192.0.2", page: 1, total: 2, wantID: seed[1].ID},
		{query: "192.0.2", page: 2, total: 2, wantID: seed[0].ID},
		{query: "%_", page: 1, total: 1, wantID: seed[2].ID},
		{query: "", page: 1, total: 4, wantID: seed[3].ID},
	} {
		var param model.CommonParam
		param.Page, param.PageSize = tc.page, 1
		param.Query, param.SortField, param.Sort = tc.query, "created_at", enum.SortDesc
		rows, page, err := h.Handle(t.Context(), param, now.Add(-time.Minute), time.Time{}, "module:audit")
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != tc.total || len(rows) != 1 || rows[0].ID != tc.wantID {
			t.Errorf("query %q page %d expected total %d and ID %d, got %+v and %+v",
				tc.query, tc.page, tc.total, tc.wantID, page, rows)
		}
	}
}

func TestAuditPageBoundaries(t *testing.T) {
	t.Parallel()
	db := sqlitetest.OpenPrivateMemoryDB(t)
	if err := db.AutoMigrate(&dbmodel.ModelCallAudit{}, &dbmodel.CronCallAudit{}, &dbmodel.DemoAccessAudit{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for range 4 {
		if err := db.Create(&dbmodel.ModelCallAudit{APIKeyID: 1, CreatedAt: now}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&dbmodel.CronCallAudit{BaseModel: dbmodel.BaseModel{CreatedAt: now}}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&dbmodel.DemoAccessAudit{BaseModel: dbmodel.BaseModel{CreatedAt: now}}).Error; err != nil {
			t.Fatal(err)
		}
	}
	models := repository.NewAuditRepository(db, nil)
	crons := repository.NewCronCallAuditRepository(db, nil)
	demos := repository.NewDemoAccessAuditRepository(db)
	var zero time.Time
	for _, page := range []int{1, 2, 3, math.MaxInt} {
		var param model.CommonParam
		param.Page, param.PageSize = page, 2
		param.SortField, param.Sort = "created_at", enum.SortDesc
		check := func(name string, info *model.PageInfo, err error, n int, id func(int) uint) {
			t.Helper()
			if err != nil || info.Total != 4 || info.Page != page {
				t.Fatalf("%s page=%d info=%+v err=%v", name, page, info, err)
			}
			if page > 2 {
				if n != 0 {
					t.Errorf("%s page=%d wrapped to %d rows", name, page, n)
				}
				return
			}
			want := uint(6 - page*2)
			if n != 2 || id(0) != want || id(1) != want-1 {
				t.Errorf("%s page=%d expected IDs %d,%d", name, page, want, want-1)
			}
		}
		a, info, err := models.ListByAPIKeyIDs(t.Context(), []uint{1}, param, zero, zero, nil)
		check("model", info, err, len(a), func(i int) uint { return a[i].AggregateID() })
		c, info, err := crons.List(t.Context(), param, zero, zero, "")
		check("cron", info, err, len(c), func(i int) uint { return c[i].ID })
		d, info, err := demos.List(t.Context(), param, zero, zero, "")
		check("demo", info, err, len(d), func(i int) uint { return d[i].ID })
		param.SortField, param.Sort = "", ""
		c, info, err = crons.List(t.Context(), param, zero, zero, "")
		check("cron default", info, err, len(c), func(i int) uint { return c[i].ID })
	}
}
