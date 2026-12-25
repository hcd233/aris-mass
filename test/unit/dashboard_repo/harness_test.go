package dashboard_repo

import (
	"strings"
	"testing"

	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
)

func TestHarnessEvaluationFiltersBeforeExpansion(t *testing.T) {
	t.Parallel()
	db, captured := newDryRunDB(t)
	repo := repository.NewDashboardRepository(db, newReadCache(t))
	if rows, err := repo.QueryHarnessEvaluation(t.Context(), []uint{}, rangeStart, rangeEnd, ""); err != nil || len(rows) != 0 || len(captured.all()) != 0 {
		t.Fatalf("empty key scope queried data: %v, %v", rows, err)
	}
	if _, err := repo.QueryHarnessEvaluation(t.Context(), []uint{11, 12}, rangeStart, rangeEnd, "r1"); err != nil {
		t.Fatal(err)
	}
	queries := captured.all()
	// DryRun 也会为嵌入的 GORM 子查询触发一次回调；最终 SQL 必须包含整个权限子查询。
	if len(queries) != 2 || !strings.Contains(queries[1], queries[0]) {
		t.Fatalf("missing scoped subquery in aggregate: %v", queries)
	}
	q := strings.ToLower(queries[1])
	assertSQLContains(t, q, "api_key_id in", "created_at >=", "created_at <", "updated_at <", "deleted_at = 0", "lower(client_ua)", "with ordinality")
	for _, field := range []string{"reasoning_content", "arguments", "raw_content", "model_call_audits"} {
		if strings.Contains(q, field) {
			t.Fatalf("unexpected projection or join: %s", field)
		}
	}
}
