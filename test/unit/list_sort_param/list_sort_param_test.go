package list_sort_param

import (
	"reflect"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/model"
)

// TestSortParamBindsSortFieldFromQuery 守护 sortField 的 huma 绑定。
//
// 回归背景：SortField 曾只有 `json:"sortField"` 标签，huma 只认 path/query/header/
// form/cookie 这类来源标签，缺少时该字段被静默忽略、永远零值——嵌入 CommonParam 的
// apikey/user/trigger 列表接口因此把 sortField 当成不存在，dao.Paginate 恒按 id 排序。
func TestSortParamBindsSortFieldFromQuery(t *testing.T) {
	t.Parallel()

	field, ok := reflect.TypeFor[model.SortParam]().FieldByName("SortField")
	if !ok {
		t.Fatal("model.SortParam must declare SortField")
	}
	if got := field.Tag.Get("query"); got != "sortField" {
		t.Errorf("SortField must carry query:\"sortField\" so huma binds it, got %q", got)
	}

	sortField, ok := reflect.TypeFor[model.SortParam]().FieldByName("Sort")
	if !ok {
		t.Fatal("model.SortParam must declare Sort")
	}
	if got := sortField.Tag.Get("query"); got != "sort" {
		t.Errorf("Sort must carry query:\"sort\", got %q", got)
	}
}

// TestBatchDeleteMaxIDsIsBounded 守护批量删除的条数上限存在且为正数：
// 删除按 ID 逐条校验归属并执行（2N 次往返），且 ids 走 query 受 URL 长度限制。
func TestBatchDeleteMaxIDsIsBounded(t *testing.T) {
	t.Parallel()

	if constant.BatchDeleteMaxIDs <= 0 {
		t.Fatal("constant.BatchDeleteMaxIDs must be a positive bound")
	}
}
