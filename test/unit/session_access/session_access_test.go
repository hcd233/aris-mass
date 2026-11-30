package session_access

import (
	"context"
	"slices"
	"testing"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/model"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/handler"
	"github.com/hcd233/aris-mass/internal/infrastructure/cache"
)

type captureList struct {
	got sessionport.ListSessionsByUserQuery
}

func (c *captureList) Handle(_ context.Context, q sessionport.ListSessionsByUserQuery) ([]*sessionport.SessionSummaryView, *model.PageInfo, error) {
	c.got = q
	return nil, &model.PageInfo{}, nil
}

type captureMeta struct {
	got sessionport.GetSessionMetaByUserQuery
}

func (c *captureMeta) Handle(_ context.Context, q sessionport.GetSessionMetaByUserQuery) (*sessionport.SessionMetaView, error) {
	c.got = q
	return &sessionport.SessionMetaView{ID: q.SessionID}, nil
}

type demoAllowlist struct {
	ids   []uint
	calls int
}

func (d *demoAllowlist) AllowedIDs(context.Context) ([]uint, error) {
	d.calls++
	return d.ids, nil
}

func (d *demoAllowlist) IsAllowed(context.Context, uint) (bool, error) { return true, nil }

type noShares struct{ cache.ShareCache }

func (noShares) GetSessionShareIDs(context.Context, []uint) (map[uint]string, error) {
	return map[uint]string{}, nil
}

func (noShares) GetSessionShareID(context.Context, uint) (string, error) { return "", nil }

// TestSessionAccessScopeByPermission 锁定 handler 把权限翻译成查询视角的规则：
// 列表只按 demo 白名单过滤，详情对 demo 越过属主校验但带白名单；非 demo 不加载白名单。
func TestSessionAccessScopeByPermission(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name           string
		permission     enum.Permission
		wantListAdmin  bool
		wantMetaAdmin  bool
		wantDemo       bool
		wantAllowed    []uint
		wantDemoLoaded int
	}{
		{name: "user", permission: enum.PermissionUser},
		{name: "admin", permission: enum.PermissionAdmin, wantListAdmin: true, wantMetaAdmin: true},
		{name: "demo", permission: enum.PermissionDemo, wantMetaAdmin: true, wantDemo: true, wantAllowed: []uint{3, 5}, wantDemoLoaded: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			list, meta, demo := &captureList{}, &captureMeta{}, &demoAllowlist{ids: []uint{3, 5}}
			h := handler.NewSessionHandler(handler.SessionDependencies{
				ListByUser:    list,
				GetMetaByUser: meta,
				ShareCache:    noShares{},
				DemoAccess:    demo,
			})
			ctx := context.WithValue(t.Context(), constant.CtxKeyUserID, uint(7))
			ctx = context.WithValue(ctx, constant.CtxKeyPermission, tc.permission)

			if _, err := h.HandleListSessionsByUser(ctx, &dto.ListSessionsByUserReq{}); err != nil {
				t.Fatalf("list: %v", err)
			}
			if _, err := h.HandleGetSessionMetadata(ctx, &dto.GetSessionMetadataReq{SessionID: 3}); err != nil {
				t.Fatalf("meta: %v", err)
			}

			if list.got.UserID != 7 || list.got.IsAdmin != tc.wantListAdmin || list.got.IsDemo != tc.wantDemo || !slices.Equal(list.got.SessionIDs, tc.wantAllowed) {
				t.Errorf("list query = %+v", list.got)
			}
			if meta.got.UserID != 7 || meta.got.IsAdmin != tc.wantMetaAdmin || meta.got.IsDemo != tc.wantDemo || !slices.Equal(meta.got.AllowedSessionIDs, tc.wantAllowed) {
				t.Errorf("meta query = %+v", meta.got)
			}
			if demo.calls != tc.wantDemoLoaded {
				t.Errorf("demo allowlist loaded %d times, want %d", demo.calls, tc.wantDemoLoaded)
			}
		})
	}
}
