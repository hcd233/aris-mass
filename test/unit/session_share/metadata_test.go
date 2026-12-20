package session_share

import (
	"context"
	"maps"
	"testing"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/application/session/query"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/handler"
)

type sessionMetadataSource struct{ view *sessionport.SessionMetaView }

func (s sessionMetadataSource) Handle(context.Context, sessionport.GetSessionMetaByUserQuery) (*sessionport.SessionMetaView, error) {
	return s.view, nil
}

func TestShareMetadataProjectsOnlyPublicFields(t *testing.T) {
	t.Parallel()
	original := map[string]string{
		"topic":                                 "example",
		constant.SessionMetadataClientSessionID: "session-one",
		constant.SessionMetadataAgentID:         "agent-one",
		constant.SessionMetadataParentAgentID:   "group-one",
	}
	view := &sessionport.SessionMetaView{ID: 1, Metadata: maps.Clone(original)}
	shares := newMockShareCache()
	shareID, _, err := shares.CreateShare(t.Context(), 42, view.ID, constant.ShareTTLDefault)
	if err != nil {
		t.Fatal(err)
	}
	h := handler.NewSessionHandler(handler.SessionDependencies{
		GetMetaByUser: sessionMetadataSource{view: view}, ShareCache: shares,
	})
	public, err := h.HandleGetShareMetadata(t.Context(), &dto.GetShareMetadataReq{ShareID: shareID})
	if err != nil {
		t.Fatal(err)
	}
	if got := public.Body.Session.Metadata; !maps.Equal(got, map[string]string{"topic": "example"}) {
		t.Errorf("public metadata = %v; want only topic", got)
	}
	owner, err := h.HandleGetSessionMetadata(ctxWithUser(42), &dto.GetSessionMetadataReq{SessionID: view.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(view.Metadata, original) || !maps.Equal(owner.Body.Session.Metadata, original) {
		t.Error("sharing changed the source or the owner's metadata")
	}
}

type messageCache struct{ sessionport.SessionDetailCache }

func (messageCache) GetMessages(
	context.Context,
	[]uint,
) (hits map[uint]*sessionport.MessageCacheRecord, missing []uint, err error) {
	return map[uint]*sessionport.MessageCacheRecord{9: {ID: 9}}, nil, nil
}

func TestShareMessagesOmitPrivatePositions(t *testing.T) {
	t.Parallel()
	shares := newMockShareCache()
	shareID, _, err := shares.CreateShare(
		t.Context(),
		42,
		1,
		constant.ShareTTLDefault,
	)
	if err != nil {
		t.Fatal(err)
	}
	meta := sessionMetadataSource{view: &sessionport.SessionMetaView{ID: 1, MessageIDs: []uint{9}}}
	h := handler.NewSessionHandler(handler.SessionDependencies{
		ShareCache:   shares,
		ListMessages: query.NewListSessionMessagesHandler(nil, meta, messageCache{}),
	})
	owner, err := h.HandleListSessionMessages(ctxWithUser(42), &dto.ListSessionMessagesReq{
		SessionID: 1, Page: 1, PageSize: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if items := owner.Body.Messages; len(items) != 1 || items[0].MessageIndex == nil || *items[0].MessageIndex != 0 {
		t.Fatalf("private messages = %+v, want index 0", items)
	}
	public, err := h.HandleListShareMessages(t.Context(), &dto.ListShareMessagesReq{
		ShareID: shareID, Page: 1, PageSize: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if items := public.Body.Messages; len(items) != 1 || items[0].ID != 9 || items[0].MessageIndex != nil {
		t.Fatalf("public messages = %+v, want message 9 without index", items)
	}
}
