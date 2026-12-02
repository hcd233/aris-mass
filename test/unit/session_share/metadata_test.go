package session_share

import (
	"context"
	"maps"
	"testing"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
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
