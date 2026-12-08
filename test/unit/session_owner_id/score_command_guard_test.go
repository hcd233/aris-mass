package session_owner_id

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/application/session/command"
	"github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	"github.com/hcd233/aris-mass/internal/domain/session"
	"github.com/hcd233/aris-mass/internal/domain/session/aggregate"
	"github.com/hcd233/aris-mass/internal/domain/session/vo"
)

// fakeScoreSessionRepo 嵌入接口，只覆写评分路径用到的方法
type fakeScoreSessionRepo struct {
	session.SessionRepository
	sess         *aggregate.Session
	scoreUpdated bool
	scoreDeleted bool
	writeErr     error
}

func (f *fakeScoreSessionRepo) FindByID(_ context.Context, _ uint) (*aggregate.Session, error) {
	return f.sess, nil
}

func (f *fakeScoreSessionRepo) UpdateScore(_ context.Context, _ uint, _ vo.SessionScore) error {
	f.scoreUpdated = true
	return f.writeErr
}

func (f *fakeScoreSessionRepo) DeleteScore(_ context.Context, _ uint) error {
	f.scoreDeleted = true
	return f.writeErr
}

// fakeOwnerKeys 嵌入接口，只覆写 LookupIDsByUserID
type fakeOwnerKeys struct {
	apikey.APIKeyRepository
	ids []uint
}

func (f *fakeOwnerKeys) LookupIDsByUserID(_ context.Context, _ uint) ([]uint, error) {
	return f.ids, nil
}

// sessionOwnedBy 构造归属给定 key ID、名称为同名攻击面 "shared-name" 的会话
func sessionOwnedBy(apiKeyID uint) *aggregate.Session {
	return aggregate.RestoreSession(1, vo.APIKeyOwnerID(apiKeyID), "shared-name",
		[]uint{1}, nil, nil, vo.SessionScore{}, time.Now(), time.Now())
}

type fakeScoreCache struct {
	port.SessionDetailCache
	deletedID uint
	err       error
}

func (c *fakeScoreCache) DeleteSessionMeta(_ context.Context, id uint) error {
	c.deletedID = id
	return c.err
}

func TestScoreCommands(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"score", "revoke"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name                        string
				sess                        *aggregate.Session
				permission                  enum.Permission
				writeErr, cacheErr, wantErr error
				wantWrite                   bool
			}{
				{name: "owner", sess: sessionOwnedBy(1), permission: enum.PermissionUser, wantWrite: true},
				{name: "foreign", sess: sessionOwnedBy(2), permission: enum.PermissionUser, wantErr: ierr.ErrDataNotExists},
				{name: "missing", permission: enum.PermissionUser, wantErr: ierr.ErrDataNotExists},
				{name: "orphan", sess: sessionOwnedBy(0), permission: enum.PermissionUser, wantErr: ierr.ErrDataNotExists},
				{name: "admin", sess: sessionOwnedBy(0), permission: enum.PermissionAdmin, wantWrite: true},
				{
					name: "write failure", sess: sessionOwnedBy(1), permission: enum.PermissionUser,
					writeErr: ierr.ErrDBUpdate, wantErr: ierr.ErrDBUpdate, wantWrite: true,
				},
				{
					name: "cache failure", sess: sessionOwnedBy(1), permission: enum.PermissionUser,
					cacheErr: ierr.ErrInternal, wantWrite: true,
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					repo := &fakeScoreSessionRepo{sess: tc.sess, writeErr: tc.writeErr}
					keys := &fakeOwnerKeys{ids: []uint{1}}
					cache := &fakeScoreCache{err: tc.cacheErr}
					const sessionID = 1
					var err error
					if action == "score" {
						h := command.NewScoreSessionHandler(repo, keys, cache)
						var at *time.Time
						at, err = h.Handle(t.Context(), port.ScoreSessionCommand{
							SessionID: sessionID, Score: 3, RequesterID: 10, RequesterPermission: tc.permission,
						})
						if (at != nil) != (tc.wantErr == nil) {
							t.Fatalf("score timestamp = %v, want success = %v", at, tc.wantErr == nil)
						}
					} else {
						h := command.NewDeleteScoreSessionHandler(repo, keys, cache)
						err = h.Handle(t.Context(), port.DeleteScoreSessionCommand{
							SessionID: sessionID, RequesterID: 10, RequesterPermission: tc.permission,
						})
					}
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("error = %v, want %v", err, tc.wantErr)
					}
					wantUpdate := tc.wantWrite && action == "score"
					wantDelete := tc.wantWrite && action == "revoke"
					if repo.scoreUpdated != wantUpdate || repo.scoreDeleted != wantDelete {
						t.Fatalf("updated = %t, deleted = %t, want write = %t", repo.scoreUpdated, repo.scoreDeleted, tc.wantWrite)
					}
					var wantDeletedID uint
					if tc.wantErr == nil {
						wantDeletedID = sessionID
					}
					if cache.deletedID != wantDeletedID {
						t.Fatalf("deleted cache id = %d, want %d", cache.deletedID, wantDeletedID)
					}
				})
			}
		})
	}
}

func TestInvalidScoreDoesNotChangeSessionOrCache(t *testing.T) {
	t.Parallel()
	repo := &fakeScoreSessionRepo{sess: sessionOwnedBy(1)}
	cache := &fakeScoreCache{}
	h := command.NewScoreSessionHandler(repo, &fakeOwnerKeys{ids: []uint{1}}, cache)
	_, err := h.Handle(t.Context(), port.ScoreSessionCommand{
		SessionID: 1, Score: 6, RequesterID: 10, RequesterPermission: enum.PermissionUser,
	})
	if !errors.Is(err, ierr.ErrValidation) || repo.scoreUpdated || cache.deletedID != 0 {
		t.Fatalf("invalid score: error = %v, updated = %t, deleted cache id = %d", err, repo.scoreUpdated, cache.deletedID)
	}
}
