package message_dedup

import (
	"slices"
	"testing"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"gorm.io/gorm"
)

func storeTurn(t *testing.T, db *gorm.DB, owner uint, modelID string, messages ...*vo.UnifiedMessage) dbmodel.Session {
	t.Helper()
	pm := pool.NewPoolManager(db, nil, nil, nil, nil)
	task := &dto.MessageStoreTask{Ctx: t.Context(), APIKeyID: owner, ModelID: modelID, Messages: messages, OutputCount: 1}
	if err := pm.SubmitMessageStoreTask(task); err != nil {
		t.Fatal(err)
	}
	if err := pm.StopWithContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	var session dbmodel.Session
	if err := db.Where("api_key_id = ? AND deleted_at = 0", owner).Last(&session).Error; err != nil {
		t.Fatal(err)
	}
	if len(session.MessageIDs) != len(messages) {
		t.Fatalf("stored %d messages, want %d", len(session.MessageIDs), len(messages))
	}
	return session
}

func TestCaptureKeepsToolIdentities(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	calls := equivalentToolCallMessages()
	first := storeTurn(t, db, 1, "model", calls[0])
	second := storeTurn(t, db, 1, "model", calls[1])
	if first.MessageIDs[0] == second.MessageIDs[0] {
		t.Fatal("different calls reused the first call ID")
	}
	var row dbmodel.Message
	if err := db.First(&row, second.MessageIDs[0]).Error; err != nil || row.Message.ToolCalls[0].ID != "call_999" {
		t.Fatalf("second call lost: %+v, %v", row, err)
	}
}

func TestCaptureKeepsReasoningSeparate(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	text := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "answer"}}
	thought := &vo.UnifiedMessage{Role: enum.RoleAssistant, ReasoningContent: "answer"}
	first := storeTurn(t, db, 1, "model", text)
	second := storeTurn(t, db, 2, "model", thought)
	if first.MessageIDs[0] == second.MessageIDs[0] {
		t.Fatal("reasoning and ordinary text must not share storage")
	}
	var row dbmodel.Message
	if err := db.First(&row, first.MessageIDs[0]).Error; err != nil || row.Message.ReasoningContent != "" || row.Message.Content.Text != "answer" {
		t.Fatalf("original message changed: %+v, %v", row, err)
	}
}

func TestCaptureDoesNotGuessBetweenEqualReplies(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	q := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "question"}}
	a := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "same answer"}}
	storeTurn(t, db, 1, "A", q, a)
	storeTurn(t, db, 1, "B", q, a)
	third := storeTurn(t, db, 1, "C", q, a, q, a)
	var history dbmodel.Message
	if err := db.First(&history, third.MessageIDs[1]).Error; err != nil || history.ModelID != "" {
		t.Fatalf("ambiguous origin attributed to %q: %v", history.ModelID, err)
	}
}

func TestCapturePreservesModelAcrossTurns(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	q := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "question"}}
	a := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "answer"}}
	first := storeTurn(t, db, 1, "A", q, a)
	second := storeTurn(t, db, 1, "B", q, a, q, a)
	if first.ID != second.ID || !slices.Equal(first.MessageIDs, second.MessageIDs[:2]) || !slices.Equal(second.ModelIDs, []string{"A", "B"}) {
		t.Fatalf("lost original model or conversation: %d %v -> %d %v, models %v", first.ID, first.MessageIDs, second.ID, second.MessageIDs, second.ModelIDs)
	}
	other := storeTurn(t, db, 2, "C", q, a, q, a)
	var history dbmodel.Message
	if err := db.First(&history, other.MessageIDs[1]).Error; err != nil || history.ModelID != "" {
		t.Fatalf("unproven history must have unknown model, got %q: %v", history.ModelID, err)
	}
}
