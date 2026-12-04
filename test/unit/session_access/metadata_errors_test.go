package session_access

import (
	"context"
	"errors"
	"testing"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/application/session/query"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/domain/apikey"
	"github.com/hcd233/aris-mass/internal/domain/session"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/handler"
)

type metadataRepo struct {
	session.SessionReadRepository
	projection *session.SessionMetaProjection
	err        error
}

func (r metadataRepo) GetSessionMeta(context.Context, uint) (*session.SessionMetaProjection, error) {
	return r.projection, r.err
}

type metadataCache struct{ sessionport.SessionDetailCache }

func (metadataCache) GetSessionMeta(context.Context, uint) (*sessionport.SessionMetaCacheRecord, error) {
	return nil, nil
}
func (metadataCache) SetSessionMeta(context.Context, *sessionport.SessionMetaCacheRecord) error {
	return nil
}

type ownerKeys struct{ apikey.APIKeyRepository }

func (ownerKeys) LookupIDsByUserID(context.Context, uint) ([]uint, error) { return []uint{7}, nil }

func TestMetadataErrorCodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		permission enum.Permission
		repo       metadataRepo
		code       int
	}{
		{"admin missing", enum.PermissionAdmin, metadataRepo{}, 10003},
		{"user missing", enum.PermissionUser, metadataRepo{}, 10003},
		{"user outside ownership", enum.PermissionUser, metadataRepo{projection: &session.SessionMetaProjection{ID: 1, APIKeyID: 8}}, 10003},
		{"demo outside allowlist", enum.PermissionDemo, metadataRepo{}, 10003},
		{"storage failure", enum.PermissionUser, metadataRepo{err: ierr.ErrDBQuery}, 10000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := handler.NewSessionHandler(handler.SessionDependencies{
				GetMetaByUser: query.NewGetSessionMetaByUserHandler(tc.repo, ownerKeys{}, metadataCache{}, nil),
				DemoAccess:    &demoAllowlist{},
			})
			ctx := context.WithValue(t.Context(), constant.CtxKeyPermission, tc.permission)
			_, err := h.HandleGetSessionMetadata(ctx, &dto.GetSessionMetadataReq{SessionID: 1})
			var biz *model.Error
			if !errors.As(err, &biz) || biz.Code != tc.code {
				t.Fatalf("want error code %d, got %v", tc.code, err)
			}
		})
	}
}
