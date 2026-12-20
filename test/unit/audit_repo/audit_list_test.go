package audit_repo

import (
	"testing"
	"time"

	cronquery "github.com/hcd233/aris-mass/internal/application/cronaudit/query"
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
