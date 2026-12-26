package message_dedup

import (
	"testing"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
)

func TestCaptureHistoryOnlyDoesNotAttributeLastReply(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	pm := pool.NewPoolManager(db, nil, nil, nil, nil)
	input := []*vo.UnifiedMessage{
		{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "question"}},
		{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "imported"}},
	}
	task := &dto.MessageStoreTask{Ctx: t.Context(), APIKeyID: 7, ModelID: "not called", Messages: input}
	if err := pm.SubmitMessageStoreTask(task); err != nil {
		t.Fatal(err)
	}
	if err := pm.StopWithContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	var captured dbmodel.Session
	if err := db.First(&captured).Error; err != nil || len(captured.ModelIDs) != 0 {
		t.Fatalf("history attributed to %v: %v", captured.ModelIDs, err)
	}
}

func TestUnverifiedHistoryIsScopedAndLiteral(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	q := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "run"}}
	reply := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "ok"}}
	capture := func(owner uint, args string) uint {
		tool := &vo.UnifiedMessage{Role: enum.RoleAssistant, ToolCalls: []*vo.UnifiedToolCall{
			{ID: "same", Name: "test", Arguments: args},
		}}
		return storeTurn(t, db, owner, "current", q, tool, q, reply).MessageIDs[1]
	}
	if capture(1, "{}") == capture(2, "{}") {
		t.Error("unverified assistant messages shared across keys")
	}
	if capture(3, "{ }") == capture(3, "{}") {
		t.Error("tool argument bytes silently changed")
	}
}

func TestSameModelWithTwoPhysicalRowsIsOneSource(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	q := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "ask"}}
	a := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "answer"}}
	first := storeTurn(t, db, 1, "A", q, a)
	legacy := &dbmodel.Message{Message: a, ModelID: "A", CheckSum: vo.ComputeMessageChecksum(a, "A", nil)}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatal(err)
	}
	duplicate := &dbmodel.Session{APIKeyID: 1, MessageIDs: []uint{first.MessageIDs[0], legacy.ID}, ToolIDs: []uint{}, ModelIDs: []string{"A"}}
	if err := db.Create(duplicate).Error; err != nil {
		t.Fatal(err)
	}
	pm := pool.NewPoolManager(db, nil, nil, nil, nil)
	task := &dto.MessageStoreTask{Ctx: t.Context(), APIKeyID: 1, ModelID: "B", Messages: []*vo.UnifiedMessage{q, a, q, a}, OutputCount: 1}
	if err := pm.SubmitMessageStoreTask(task); err != nil {
		t.Fatal(err)
	}
	if err := pm.StopWithContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got dbmodel.Session
	if err := db.First(&got, first.ID).Error; err != nil || len(got.ModelIDs) != 2 || got.ModelIDs[0] != "A" || got.ModelIDs[1] != "B" {
		t.Fatalf("identical proof lost for model A: %v, %v", got.ModelIDs, err)
	}
}

func TestLegacyReasoningDoesNotShadowNewAnswer(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	text := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "answer"}}
	legacy := &dbmodel.Message{ModelID: "model", Message: &vo.UnifiedMessage{
		Role: enum.RoleAssistant, ReasoningContent: "answer",
	}, CheckSum: vo.ComputeMessageChecksum(text, "model", nil)}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatal(err)
	}
	if got := storeTurn(t, db, 1, "model", text); got.MessageIDs[0] == legacy.ID {
		t.Fatal("old thought returned as ordinary text")
	}
}

func TestLegacyToolHistoryRequiresStoredCallID(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	q := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "search"}}
	tool := &vo.UnifiedMessage{Role: enum.RoleAssistant, ToolCalls: []*vo.UnifiedToolCall{
		{ID: "call_1", Name: "search", Arguments: `{"q":"go"}`},
	}}
	rows := []*dbmodel.Message{
		{Message: q, CheckSum: vo.ComputeMessageChecksum(q, "", nil)},
		{Message: tool, ModelID: "gpt-4", CheckSum: "a2eb4d08906ac2ddefce1207b92dda616f2765cf4a79849209ab601952c9c46e"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	old := &dbmodel.Session{APIKeyID: 1, MessageIDs: []uint{rows[0].ID, rows[1].ID}, ToolIDs: []uint{}, ModelIDs: []string{"gpt-4"}}
	if err := db.Create(old).Error; err != nil {
		t.Fatal(err)
	}
	retry := storeTurn(t, db, 1, "gpt-4", q, tool)
	if retry.ID != old.ID || retry.MessageIDs[1] != rows[1].ID {
		t.Errorf("same-model retry split old conversation: %d -> %d", old.ID, retry.ID)
	}
	answer := &vo.UnifiedMessage{Role: enum.RoleAssistant, Content: &vo.UnifiedContent{Text: "answer"}}
	got := storeTurn(t, db, 1, "model", q, tool, q, answer)
	if got.ID != old.ID || got.MessageIDs[1] != rows[1].ID {
		t.Errorf("matching legacy tool call split: %+v", got)
	}
	tool.ToolCalls[0].ID = "call_2"
	fork := storeTurn(t, db, 1, "model", q, tool, q, answer)
	if fork.ID == old.ID || fork.MessageIDs[1] == rows[1].ID {
		t.Error("different tool ID incorrectly merged by legacy digest")
	}
}
