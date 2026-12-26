package message_dedup

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	"github.com/hcd233/aris-mass/internal/dto"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/pool"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("failed to open sqlite db: %v", err)
	}
	if err := db.AutoMigrate(&dbmodel.Message{}, &dbmodel.Tool{}, &dbmodel.Session{}); err != nil {
		t.Fatalf("failed to migrate sqlite db: %v", err)
	}
	return db
}

func equivalentToolCallMessages() []*vo.UnifiedMessage {
	return []*vo.UnifiedMessage{
		{
			Role: enum.RoleAssistant,
			ToolCalls: []*vo.UnifiedToolCall{
				{ID: "call_001", Name: "read", Arguments: `{"path":"README.md"}`},
			},
		},
		{
			Role: enum.RoleAssistant,
			ToolCalls: []*vo.UnifiedToolCall{
				{ID: "call_999", Name: "read", Arguments: `{"path":"README.md"}`},
			},
		},
	}
}

// TestMessageStoreTask_MapsExistingAndNewChecksumsInOrder 混合已存在与新消息/工具时，
// 会话引用的 ID 必须按输入顺序精确对应各自 checksum（不能因冲突跳过导致错位）。
func TestMessageStoreTask_MapsExistingAndNewChecksumsInOrder(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	pm := pool.NewPoolManager(db, nil, nil, nil, nil)

	existingMsg := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "existing"}}
	newMsg := &vo.UnifiedMessage{Role: enum.RoleUser, Content: &vo.UnifiedContent{Text: "new"}}
	seededMsg := &dbmodel.Message{Message: existingMsg, CheckSum: vo.ComputeMessageChecksum(existingMsg, "", nil)}
	if err := db.Create(seededMsg).Error; err != nil {
		t.Fatalf("seed message: %v", err)
	}

	existingTool := &vo.UnifiedTool{Name: "tool-a", Description: "existing"}
	newTool := &vo.UnifiedTool{Name: "tool-b", Description: "new"}
	seededTool := &dbmodel.Tool{Tool: existingTool, CheckSum: vo.ComputeToolChecksum(existingTool)}
	if err := db.Create(seededTool).Error; err != nil {
		t.Fatalf("seed tool: %v", err)
	}

	task := &dto.MessageStoreTask{
		Ctx:        context.Background(),
		APIKeyName: "test-key",
		ModelID:    "deepseek-v4-pro",
		Messages:   []*vo.UnifiedMessage{existingMsg, newMsg},
		Tools:      []*vo.UnifiedTool{existingTool, newTool},
		Metadata:   map[string]string{},
	}
	if err := pm.SubmitMessageStoreTask(task); err != nil {
		t.Fatalf("SubmitMessageStoreTask returned error: %v", err)
	}
	messageIDs := waitForSessionMessageIDs(t, db)
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pm.StopWithContext(stopCtx); err != nil {
		t.Fatalf("StopWithContext returned error: %v", err)
	}

	if len(messageIDs) != 2 || messageIDs[0] != seededMsg.ID {
		t.Fatalf("messageIDs = %v, want [%d, newID]", messageIDs, seededMsg.ID)
	}
	if messageIDs[1] == 0 || messageIDs[1] == seededMsg.ID {
		t.Fatalf("new message ID = %d, want distinct non-zero ID", messageIDs[1])
	}
	var storedNew dbmodel.Message
	if err := db.First(&storedNew, messageIDs[1]).Error; err != nil {
		t.Fatalf("load new message: %v", err)
	}
	if storedNew.CheckSum != vo.ComputeMessageChecksum(newMsg, "", nil) {
		t.Fatalf("messageIDs[1] points to checksum %q, want new message checksum", storedNew.CheckSum)
	}

	var session dbmodel.Session
	if err := db.First(&session).Error; err != nil {
		t.Fatalf("load session: %v", err)
	}
	if len(session.ToolIDs) != 2 || session.ToolIDs[0] != seededTool.ID {
		t.Fatalf("session.ToolIDs = %v, want [%d, newToolID]", session.ToolIDs, seededTool.ID)
	}
	if session.ToolIDs[1] == 0 || session.ToolIDs[1] == seededTool.ID {
		t.Fatalf("new tool ID = %d, want distinct non-zero ID", session.ToolIDs[1])
	}
	var storedNewTool dbmodel.Tool
	if err := db.First(&storedNewTool, session.ToolIDs[1]).Error; err != nil {
		t.Fatalf("load new tool: %v", err)
	}
	if storedNewTool.CheckSum != vo.ComputeToolChecksum(newTool) {
		t.Fatalf("session.ToolIDs[1] points to checksum %q, want new tool checksum", storedNewTool.CheckSum)
	}
}

func TestMessageStoreTask_DeduplicatesEquivalentMessagesInsideBatch(t *testing.T) {
	t.Parallel()
	calls := equivalentToolCallMessages()
	calls[1].ToolCalls[0].ID = calls[0].ToolCalls[0].ID
	db := newTestDB(t)
	pm := pool.NewPoolManager(db, nil, nil, nil, nil)
	task := &dto.MessageStoreTask{
		Ctx:         context.Background(),
		APIKeyName:  "test-key",
		ModelID:     "deepseek-v4-pro",
		Messages:    calls,
		OutputCount: len(calls),
		Metadata:    map[string]string{},
	}

	if err := pm.SubmitMessageStoreTask(task); err != nil {
		t.Fatalf("SubmitMessageStoreTask returned error: %v", err)
	}
	ids := waitForSessionMessageIDs(t, db)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pm.StopWithContext(ctx); err != nil {
		t.Fatalf("StopWithContext returned error: %v", err)
	}
	assertDeduplicatedMessages(t, db, ids)
}

func waitForSessionMessageIDs(t *testing.T, db *gorm.DB) []uint {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var session dbmodel.Session
		err := db.First(&session).Error
		if err == nil {
			return session.MessageIDs
		}
		select {
		case <-ctx.Done():
			t.Fatalf("session was not stored before timeout: %v", err)
		case <-ticker.C:
		}
	}
}

func assertDeduplicatedMessages(t *testing.T, db *gorm.DB, ids []uint) {
	t.Helper()
	if len(ids) != 2 {
		t.Fatalf("id count = %d, want 2", len(ids))
	}
	if ids[0] == 0 || ids[0] != ids[1] {
		t.Fatalf("ids = %v, want two references to the same stored message", ids)
	}

	var count int64
	if err := db.Model(&dbmodel.Message{}).Count(&count).Error; err != nil {
		t.Fatalf("failed to count messages: %v", err)
	}
	if count != 1 {
		t.Fatalf("stored message count = %d, want 1", count)
	}
}
