package session_delete_cleanup

import (
	"context"
	"testing"
	"time"

	sessioncommand "github.com/hcd233/aris-mass/internal/application/session/command"
	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	sessionaggregate "github.com/hcd233/aris-mass/internal/domain/session/aggregate"
	sessionvo "github.com/hcd233/aris-mass/internal/domain/session/vo"
)

type mockSessionRepo struct {
	sessions map[uint]*sessionaggregate.Session
	deleted  []uint
}

func (m *mockSessionRepo) Save(context.Context, *sessionaggregate.Session) error { return nil }
func (m *mockSessionRepo) FindByID(_ context.Context, id uint) (*sessionaggregate.Session, error) {
	return m.sessions[id], nil
}
func (m *mockSessionRepo) Delete(_ context.Context, id uint) error {
	m.deleted = append(m.deleted, id)
	return nil
}
func (m *mockSessionRepo) UpdateScore(context.Context, uint, sessionvo.SessionScore) error {
	return nil
}
func (m *mockSessionRepo) DeleteScore(context.Context, uint) error { return nil }

type mockAPIKeyRepo struct {
	apikey.APIKeyRepository
	ids []uint
}

func (m *mockAPIKeyRepo) LookupIDsByUserID(context.Context, uint) ([]uint, error) {
	return m.ids, nil
}

type mockDetailCache struct {
	sessionport.SessionDetailCache
	deleted []uint
}

func (m *mockDetailCache) DeleteSessionMeta(_ context.Context, sessionID uint) error {
	m.deleted = append(m.deleted, sessionID)
	return nil
}

type mockShareCleaner struct {
	cleaned []uint
}

func (m *mockShareCleaner) DeleteSessionShares(_ context.Context, sessionID uint) error {
	m.cleaned = append(m.cleaned, sessionID)
	return nil
}

func newSession(id, ownerID uint) *sessionaggregate.Session {
	now := time.Now()
	return sessionaggregate.RestoreSession(id, sessionvo.APIKeyOwnerID(ownerID), "key", nil, nil, nil, sessionvo.SessionScore{}, now, now)
}

func TestDeleteSession_InvalidatesMetaCacheAndShares(t *testing.T) {
	t.Parallel()
	repo := &mockSessionRepo{sessions: map[uint]*sessionaggregate.Session{
		7: newSession(7, 10),
	}}
	cache := &mockDetailCache{}
	cleaner := &mockShareCleaner{}
	apiKeyRepo := &mockAPIKeyRepo{ids: []uint{10}}

	h := sessioncommand.NewDeleteSessionHandler(repo, apiKeyRepo, cache, cleaner)
	result, err := h.Handle(context.Background(), sessionport.DeleteSessionCommand{
		SessionIDs:          []uint{7},
		RequesterID:         1,
		RequesterPermission: enum.PermissionUser,
	})
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if result.DeletedCount != 1 {
		t.Fatalf("DeletedCount = %d, want 1", result.DeletedCount)
	}
	if len(cache.deleted) != 1 || cache.deleted[0] != 7 {
		t.Fatalf("DeleteSessionMeta calls = %v, want [7]", cache.deleted)
	}
	if len(cleaner.cleaned) != 1 || cleaner.cleaned[0] != 7 {
		t.Fatalf("DeleteSessionShares calls = %v, want [7]", cleaner.cleaned)
	}
}

func TestDeleteSession_NoPermissionDoesNotTouchCacheOrShares(t *testing.T) {
	t.Parallel()
	repo := &mockSessionRepo{sessions: map[uint]*sessionaggregate.Session{
		7: newSession(7, 10),
	}}
	cache := &mockDetailCache{}
	cleaner := &mockShareCleaner{}
	apiKeyRepo := &mockAPIKeyRepo{ids: []uint{999}}

	h := sessioncommand.NewDeleteSessionHandler(repo, apiKeyRepo, cache, cleaner)
	result, err := h.Handle(context.Background(), sessionport.DeleteSessionCommand{
		SessionIDs:          []uint{7},
		RequesterID:         1,
		RequesterPermission: enum.PermissionUser,
	})
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if result.DeletedCount != 0 || len(result.Failures) != 1 {
		t.Fatalf("result = %+v, want 0 deleted and 1 failure", result)
	}
	if len(cache.deleted) != 0 || len(cleaner.cleaned) != 0 {
		t.Fatalf("cache/share cleanup must not run on permission failure")
	}
}
