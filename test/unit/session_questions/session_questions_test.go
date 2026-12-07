package session_questions

import (
	"context"
	"slices"
	"testing"

	sessionport "github.com/hcd233/aris-mass/internal/application/session/port"
	"github.com/hcd233/aris-mass/internal/application/session/query"
	"github.com/hcd233/aris-mass/internal/domain/session"
)

type metaQuery struct {
	view *sessionport.SessionMetaView
}

func (m metaQuery) Handle(context.Context, sessionport.GetSessionMetaByUserQuery) (*sessionport.SessionMetaView, error) {
	return m.view, nil
}

type previewRepo struct {
	session.SessionReadRepository
	ids []uint
}

func (r *previewRepo) FindQuestionPreviews(_ context.Context, ids []uint) ([]session.QuestionPreviewProjection, error) {
	r.ids = ids
	return []session.QuestionPreviewProjection{{ID: 7}, {ID: 9, Preview: "same question"}}, nil
}

func TestListSessionQuestionsPreservesPositionsAndRepeats(t *testing.T) {
	t.Parallel()
	repo := &previewRepo{}
	getMeta := metaQuery{view: &sessionport.SessionMetaView{
		MessageIDs:  []uint{9, 2, 8, 7, 9},
		QuestionIDs: []uint{7, 8, 9, 9, 11},
	}}
	h := query.NewListSessionQuestionsHandler(repo, getMeta)
	got, err := h.Handle(t.Context(), sessionport.GetSessionMetaByUserQuery{SessionID: 1})
	if err != nil {
		t.Fatal(err)
	}
	want := []sessionport.SessionQuestionView{
		{MessageID: 9, MessageIndex: 0, Preview: "same question"},
		{MessageID: 7, MessageIndex: 3},
		{MessageID: 9, MessageIndex: 4, Preview: "same question"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("questions = %+v, want %+v", got, want)
	}
	if !slices.Equal(repo.ids, []uint{9, 8, 7}) {
		t.Fatalf("preview query must use only in-session question ids, got %v", repo.ids)
	}
}
