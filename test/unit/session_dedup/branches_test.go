package session_dedup

import (
	"slices"
	"testing"

	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
)

func TestSnapshotInvalidatesBothIDs(t *testing.T) {
	t.Parallel()
	db := newApplyTestDB(t, "dedup_invalidation")
	first := &dbmodel.Session{APIKeyID: 7, MessageIDs: []uint{1, 2}, ToolIDs: []uint{3}}
	next := &dbmodel.Session{APIKeyID: 7, MessageIDs: []uint{1, 2, 4}, ToolIDs: []uint{5}}
	for _, row := range []*dbmodel.Session{first, next} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	n, touched, err := repository.DeduplicateSessionGroup(db, next)
	if err != nil || n != 1 || !slices.Contains(touched, first.ID) || !slices.Contains(touched, next.ID) {
		t.Fatalf("expected keeper and removed ID, got n=%d touched=%v err=%v", n, touched, err)
	}
}

func BenchmarkDivergentSessions(b *testing.B) {
	rows := make([]*dbmodel.Session, 5000)
	for i := range rows {
		rows[i] = &dbmodel.Session{ID: uint(i + 1), APIKeyID: 1, MessageIDs: []uint{1, uint(i + 2), 3}}
	}
	for b.Loop() {
		if got := repository.FindRedundantSessions(rows); len(got.RedundantIDs) != 0 {
			b.Fatalf("unrelated branches removed: %v", got.RedundantIDs)
		}
	}
}
