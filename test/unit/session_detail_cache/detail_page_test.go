package session_detail_cache_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/application/session/query"
	"github.com/hcd233/aris-mass/internal/common/ierr"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/domain/session"
)

type detailMeta struct {
	sessionport.SessionMetaView
}

func (m detailMeta) Handle(context.Context, sessionport.GetSessionMetaByUserQuery) (*sessionport.SessionMetaView, error) {
	return &m.SessionMetaView, nil
}

type detailRepo struct {
	session.SessionReadRepository
	ids []uint
	err error
}

type detailCache struct {
	sessionport.SessionDetailCache
	readIDs  []uint
	messages []*sessionport.MessageCacheRecord
	tools    []*sessionport.ToolCacheRecord
}

func (s *detailCache) GetMessages(
	_ context.Context,
	ids []uint,
) (hits map[uint]*sessionport.MessageCacheRecord, missing []uint, err error) {
	s.readIDs = ids
	return map[uint]*sessionport.MessageCacheRecord{7: {ID: 7, ModelID: "cached"}}, []uint{8, 9, 8}, nil
}

func (s *detailRepo) FindMessagesByIDs(
	_ context.Context,
	ids []uint,
) ([]*session.MessageDetailProjection, error) {
	s.ids = ids
	return []*session.MessageDetailProjection{{ID: 8, ModelID: "db"}}, s.err
}

func (s *detailCache) SetMessages(_ context.Context, records []*sessionport.MessageCacheRecord) error {
	s.messages = records
	return context.DeadlineExceeded
}

func TestListSessionMessagesPreservesPositionsOnPartialHit(t *testing.T) {
	t.Parallel()
	repo, cache := &detailRepo{}, &detailCache{}
	meta := detailMeta{}
	meta.MessageIDs = []uint{1, 2, 3, 4, 5, 8, 7, 9, 8, 7, 10}
	h := query.NewListSessionMessagesHandler(repo, meta, cache)
	got, err := h.Handle(t.Context(), sessionport.ListSessionMessagesQuery{Page: 2, PageSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cache.readIDs, []uint{8, 7, 9, 8, 7}) || !slices.Equal(repo.ids, []uint{8, 9}) {
		t.Fatalf("cache ids = %v, database ids = %v", cache.readIDs, repo.ids)
	}
	if len(cache.messages) != 1 || cache.messages[0].ID != 8 {
		t.Fatalf("cache write = %+v, want only 8", cache.messages)
	}
	if got.Total != 11 || len(got.Messages) != 4 {
		t.Fatalf("total = %d, messages = %d", got.Total, len(got.Messages))
	}
	wantIDs := []uint{8, 7, 8, 7}
	wantModels := []string{"db", "cached", "db", "cached"}
	for i, pos := range []int{5, 6, 8, 9} {
		msg := got.Messages[i]
		if msg.MessageIndex == nil || *msg.MessageIndex != pos {
			t.Fatalf("message %d = %+v, want index %d", i, msg, pos)
		}
		if msg.ID != wantIDs[i] || msg.ModelID != wantModels[i] {
			t.Fatalf("message %d = %+v", i, msg)
		}
	}
}

func TestListSessionMessagesDatabaseFailure(t *testing.T) {
	t.Parallel()
	repo, cache := &detailRepo{err: context.Canceled}, &detailCache{}
	meta := detailMeta{}
	meta.MessageIDs = []uint{8, 7, 9, 8, 7}
	h := query.NewListSessionMessagesHandler(repo, meta, cache)
	got, err := h.Handle(t.Context(), sessionport.ListSessionMessagesQuery{Page: 1, PageSize: 5})
	if !ierr.ErrDBQuery.Is(err) || !errors.Is(err, context.Canceled) {
		t.Fatalf("want database error with cause, got %v", err)
	}
	if got != nil || cache.messages != nil {
		t.Fatalf("database failure returned %+v and wrote %+v", got, cache.messages)
	}
}

func (*detailCache) GetTools(
	context.Context,
	[]uint,
) (hits map[uint]*sessionport.ToolCacheRecord, missing []uint, err error) {
	return nil, nil, context.DeadlineExceeded
}

func (s *detailRepo) FindToolsByIDs(_ context.Context, ids []uint) ([]*session.ToolDetailProjection, error) {
	s.ids = ids
	return []*session.ToolDetailProjection{{ID: 5, Tool: &vo.UnifiedTool{Name: "bash"}}}, s.err
}

func (s *detailCache) SetTools(_ context.Context, records []*sessionport.ToolCacheRecord) error {
	s.tools = records
	return nil
}

func TestListSessionToolsCacheReadFailure(t *testing.T) {
	t.Parallel()
	repo, cache := &detailRepo{}, &detailCache{}
	meta := detailMeta{}
	meta.ToolIDs = []uint{1, 2, 3, 5, 7, 5}
	h := query.NewListSessionToolsHandler(repo, meta, cache)
	got, err := h.Handle(t.Context(), sessionport.ListSessionToolsQuery{Page: 2, PageSize: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repo.ids, []uint{5, 7}) {
		t.Fatalf("database ids = %v, want [5 7]", repo.ids)
	}
	if len(cache.tools) != 1 || cache.tools[0].ID != 5 {
		t.Fatalf("cache write = %+v, want only 5", cache.tools)
	}
	if got.Total != 6 || len(got.Tools) != 2 {
		t.Fatalf("total = %d, tools = %d", got.Total, len(got.Tools))
	}
	for _, tool := range got.Tools {
		if tool.ID != 5 || tool.Tool.Name != "bash" {
			t.Fatalf("unexpected tool %+v", tool)
		}
	}
}

func TestListSessionToolsDatabaseFailure(t *testing.T) {
	t.Parallel()
	repo, cache := &detailRepo{err: context.Canceled}, &detailCache{}
	meta := detailMeta{}
	meta.ToolIDs = []uint{5}
	h := query.NewListSessionToolsHandler(repo, meta, cache)
	got, err := h.Handle(t.Context(), sessionport.ListSessionToolsQuery{Page: 1, PageSize: 1})
	if !ierr.ErrDBQuery.Is(err) || !errors.Is(err, context.Canceled) {
		t.Fatalf("want database error with cause, got %v", err)
	}
	if got != nil || cache.tools != nil {
		t.Fatalf("database failure returned %+v and wrote %+v", got, cache.tools)
	}
}

func TestSessionDetailEmptyPagesSkipStorage(t *testing.T) {
	t.Parallel()
	meta := detailMeta{}
	meta.MessageIDs = []uint{1, 2}
	messages := query.NewListSessionMessagesHandler(nil, meta, nil)
	for _, number := range []int{2, math.MaxInt} {
		page, err := messages.Handle(t.Context(), sessionport.ListSessionMessagesQuery{Page: number, PageSize: 2})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 2 || page.Messages == nil || len(page.Messages) != 0 {
			t.Fatalf("out-of-range page %d = %+v", number, page)
		}
	}
	tools := query.NewListSessionToolsHandler(nil, meta, nil)
	empty, err := tools.Handle(t.Context(), sessionport.ListSessionToolsQuery{Page: 1, PageSize: 2, Keyword: "bash"})
	if err != nil || empty.Total != 0 || empty.Tools == nil || len(empty.Tools) != 0 {
		t.Fatalf("empty tool list = %+v, err = %v", empty, err)
	}
}

func TestSessionDetailChecksAccessBeforeReading(t *testing.T) {
	t.Parallel()
	meta := query.NewGetSessionMetaByUserHandler(
		nil,
		nil,
		nil,
		nil,
	)
	messages := query.NewListSessionMessagesHandler(nil, meta, nil)
	_, err := messages.Handle(t.Context(), sessionport.ListSessionMessagesQuery{SessionID: 1, IsDemo: true})
	if !ierr.ErrDataNotExists.Is(err) {
		t.Fatalf("unauthorized messages = %v", err)
	}
	tools := query.NewListSessionToolsHandler(nil, meta, nil)
	_, err = tools.Handle(t.Context(), sessionport.ListSessionToolsQuery{SessionID: 1, IsDemo: true, Keyword: "bash"})
	if !ierr.ErrDataNotExists.Is(err) {
		t.Fatalf("unauthorized search = %v", err)
	}
}
