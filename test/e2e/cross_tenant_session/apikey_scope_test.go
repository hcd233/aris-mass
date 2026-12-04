package cross_tenant_session

import (
	"net/http"
	"slices"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/dto"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
)

// 同名 Key 与无归属的历史 Key 均由真实仓储处理，列表和分页总数必须来自同一范围。
//
//nolint:paralleltest // fixture 配置进程级 JWT 并共享 SQLite，按本包约定串行。
func TestAPIKeyListScope(t *testing.T) {
	f := newCrossTenantSessionFixture(t)
	adminKey := &dbmodel.ProxyAPIKey{UserID: f.admin.ID, Name: sharedKeyName, Key: "sk-fixture-admin"}
	legacyKey := &dbmodel.ProxyAPIKey{Name: "legacy", Key: "sk-fixture-legacy"}
	if err := f.db.Create([]*dbmodel.ProxyAPIKey{adminKey, legacyKey}).Error; err != nil {
		t.Fatalf("create fixture keys: %v", err)
	}

	for _, tc := range []struct {
		name, token, scope string
		want               []uint
	}{
		{"admin management", f.tokenAdmin, "", []uint{f.keyA.ID, f.keyB.ID, adminKey.ID, legacyKey.ID}},
		{"admin personal", f.tokenAdmin, "&scope=mine", []uint{adminKey.ID}},
		{"user default", f.tokenA, "", []uint{f.keyA.ID}},
		{"user personal", f.tokenB, "&scope=mine", []uint{f.keyB.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, data := f.do(t, http.MethodGet, "/api/web/v1/apikey/list?page=1&pageSize=20"+tc.scope, tc.token, "")
			var rsp dto.ListAPIKeysRsp
			if err := sonic.Unmarshal(data, &rsp); err != nil || status != http.StatusOK || rsp.Error != nil {
				t.Fatalf("list keys: status=%d error=%+v decode=%v", status, rsp.Error, err)
			}
			var ids []uint
			for _, key := range rsp.Keys {
				ids = append(ids, key.ID)
			}
			slices.Sort(ids)
			if !slices.Equal(ids, tc.want) || rsp.PageInfo == nil || rsp.PageInfo.Total != int64(len(tc.want)) {
				t.Fatalf("IDs=%v, pageInfo=%+v; want IDs=%v with matching total", ids, rsp.PageInfo, tc.want)
			}
		})
	}
}
