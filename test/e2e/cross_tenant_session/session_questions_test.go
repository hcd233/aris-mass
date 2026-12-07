// 会话提问目录与分页位置回归（沿用本包串行 sqlite 约束）。
//
//nolint:paralleltest // 共享 sqlite 内存库，必须串行
package cross_tenant_session

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bytedance/sonic"

	"github.com/hcd233/aris-mass/internal/common/constant"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
)

func TestSessionQuestionsRejectForeignSession(t *testing.T) {
	f := newCrossTenantSessionFixture(t)
	path := fmt.Sprintf("%s/session/question/list?id=%d", constant.WebAPIPrefix, f.sessionA.ID)
	status, data := f.do(t, http.MethodGet, path, f.tokenB, "")
	requireRejected(t, status, data, "B must not read A's question previews")
}

func TestSessionMessagePageReportsOriginalPositions(t *testing.T) {
	f := newCrossTenantSessionFixture(t)
	id := f.sessionA.MessageIDs[0]
	ids, err := sonic.MarshalString([]uint{id, id, id + 1, id + 1, id, id})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.Model(&dbmodel.Session{}).Where("id = ?", f.sessionA.ID).UpdateColumn(constant.FieldMessageIDs, ids).Error; err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("%s/session/message/list?id=%d&page=2&pageSize=3", constant.WebAPIPrefix, f.sessionA.ID)
	status, data := f.do(t, http.MethodGet, path, f.tokenA, "")
	if status != http.StatusOK || bizErrorCode(t, data) != 0 {
		t.Fatalf("expected own session page, status=%d body=%s", status, data)
	}
	var body struct {
		Messages []struct {
			ID           uint `json:"id"`
			MessageIndex *int `json:"messageIndex"`
		} `json:"messages"`
	}
	if err := sonic.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 2 {
		t.Fatalf("expected two occurrences, got %s", data)
	}
	for i, m := range body.Messages {
		if m.ID != id || m.MessageIndex == nil || *m.MessageIndex != i+4 {
			t.Fatalf("wrong occurrence at %d: %s", i, data)
		}
	}
}
