package session_dedup

import (
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/domain/session/vo"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
)

func TestScoringDoesNotMoveHarnessWindow(t *testing.T) {
	t.Parallel()
	db := newApplyTestDB(t, "score_clock")
	past := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	row := &dbmodel.Session{MessageIDs: []uint{1, 2}, ToolIDs: []uint{}}
	row.UpdatedAt = past
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSessionRepository(db)
	score, err := vo.NewSessionScore(4, past.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateScore(t.Context(), row.ID, score); err != nil {
		t.Fatal(err)
	}
	var got dbmodel.Session
	if err := db.First(&got, row.ID).Error; err != nil || got.Score == nil || *got.Score != 4 || got.ScoredAt == nil || !got.UpdatedAt.Equal(past) {
		t.Fatalf("rating changed content clock: %+v %v", got, err)
	}
	if err := repo.DeleteScore(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	var untouched dbmodel.Session
	if err := db.First(&untouched, row.ID).Error; err != nil || untouched.Score == nil {
		t.Fatalf("invalid id cleared another session's score: %v", err)
	}
	if err := repo.DeleteScore(t.Context(), row.ID); err != nil {
		t.Fatal(err)
	}
	var cleared dbmodel.Session
	if err := db.First(&cleared, row.ID).Error; err != nil || cleared.Score != nil || cleared.ScoredAt != nil || !cleared.UpdatedAt.Equal(past) {
		t.Fatalf("clearing rating changed content clock: %+v %v", cleared, err)
	}
}
