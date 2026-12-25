package dashboard_service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/modelcall"
)

func (f *fakeRepo) QueryHarnessEvaluation(
	_ context.Context,
	ids []uint,
	s, e time.Time,
	fingerprint string,
) ([]*modelcall.DashboardHarnessRow, error) {
	f.record(repoCall{method: "harness", apiKeyIDs: ids, start: s, end: e, dimension: fingerprint})
	return []*modelcall.DashboardHarnessRow{{Name: "Pi", Segments: 3}}, nil
}

func TestHarnessEvaluationScope(t *testing.T) {
	t.Parallel()
	repo := &fakeRepo{}
	svc := newService(repo, []uint{3, 8}, nil)
	if _, err := svc.HarnessEvaluation(t.Context(), demo, start, end); !errors.Is(err, ierr.ErrNoPermission) {
		t.Fatalf("demo err = %v", err)
	}
	if _, err := svc.HarnessEvaluation(t.Context(), admin, end, start); !errors.Is(err, ierr.ErrValidation) {
		t.Fatalf("reversed window err = %v", err)
	}
	rows, err := newService(repo, nil, nil).HarnessEvaluation(t.Context(), user, start, end)
	if err != nil || len(rows) != 0 || repo.callCount() != 0 {
		t.Fatalf("unauthorized or empty scope reached the repository: %v, %v", rows, err)
	}
	rows, err = svc.HarnessEvaluation(t.Context(), user, start, end)
	if err != nil || len(rows) != 1 || rows[0].Segments != 3 {
		t.Fatalf("user rows = %+v, err = %v", rows, err)
	}
	if _, err := svc.HarnessEvaluation(t.Context(), admin, start, end); err != nil {
		t.Fatal(err)
	}
	calls := repo.callsOf("harness")
	if len(calls) != 2 || !slices.Equal(calls[0].apiKeyIDs, []uint{3, 8}) || calls[1].apiKeyIDs != nil {
		t.Fatalf("unexpected scopes: %+v", calls)
	}
	if !calls[0].start.Equal(start) || !calls[0].end.Equal(end) {
		t.Fatalf("unexpected time window: %+v", calls[0])
	}
}
