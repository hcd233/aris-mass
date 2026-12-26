package message_dedup

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/vo"
	dbmodel "github.com/hcd233/aris-mass/internal/infrastructure/database/model"
	"github.com/hcd233/aris-mass/internal/infrastructure/repository"
	"gorm.io/gorm"
)

func lateMessage(role enum.Role, text, model string) *dbmodel.Message {
	msg := &vo.UnifiedMessage{Role: role, Content: &vo.UnifiedContent{Text: text}}
	return &dbmodel.Message{Message: msg, ModelID: model, CheckSum: vo.ComputeStoredMessageChecksum(msg, model, 7)}
}

func seedLateTurn(t *testing.T, db *gorm.DB) (rows []*dbmodel.Message, long, short *dbmodel.Session) {
	t.Helper()
	rows = []*dbmodel.Message{
		lateMessage(enum.RoleUser, "Q", ""),
		lateMessage(enum.RoleAssistant, "A", ""),
		lateMessage(enum.RoleUser, "Q2", ""),
		lateMessage(enum.RoleAssistant, "B", "model-b"),
		lateMessage(enum.RoleAssistant, "A", "model-a"),
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	score := 4
	long = &dbmodel.Session{
		APIKeyID: 7, MessageIDs: []uint{rows[0].ID, rows[1].ID, rows[2].ID, rows[3].ID},
		Questions: []uint{rows[0].ID, rows[2].ID}, ToolIDs: []uint{3, 8}, ModelIDs: []string{"model-b"},
		Score: &score, Metadata: map[string]string{"turn": "second"},
	}
	short = &dbmodel.Session{
		APIKeyID: 7, MessageIDs: []uint{rows[0].ID, rows[4].ID}, ToolIDs: []uint{7, 8}, ModelIDs: []string{"model-a"},
	}
	// ON CONFLICT DO NOTHING 后回填 ID 不可靠，只有会话引用能确定消息顺序。
	for _, row := range rows {
		row.ID = 0
	}
	return rows, long, short
}

// 直接写入两个预读都未看见对方的快照，固定最后一个执行提交后去重的 worker。
func TestDeduplicateCaptureLateTurn(t *testing.T) {
	t.Parallel()
	for _, last := range []string{"short", "long", "rated long", "delayed long callback"} {
		t.Run(last, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			rows, long, short := seedLateTurn(t, db)
			evidence := map[*dbmodel.Session][]*dbmodel.Message{
				long: rows[:4], short: {rows[0], rows[4]},
			}
			first, second := long, short
			keeper := long
			if last == "long" || last == "rated long" {
				first, second = short, long
			}
			if last == "long" {
				short.Score, long.Score = long.Score, nil
				keeper = short
			}
			if last == "delayed long callback" {
				long.Score = nil
			}
			for _, row := range []*dbmodel.Session{first, second} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			if last == "delayed long callback" {
				first, second = short, long
			}
			n, touched, err := repository.DeduplicateCapture(db, second, evidence[second])
			if err != nil || n != 1 || len(touched) != 2 || !slices.Contains(touched, long.ID) || !slices.Contains(touched, short.ID) {
				t.Fatalf("expected both cache IDs and one merge, n=%d touched=%v err=%v", n, touched, err)
			}
			n, touched, err = repository.DeduplicateCapture(db, first, evidence[first])
			if err != nil || n != 0 || len(touched) != 0 {
				t.Fatalf("stale callback changed the group: n=%d touched=%v err=%v", n, touched, err)
			}
			var live []dbmodel.Session
			if err := db.Where("deleted_at = 0").Find(&live).Error; err != nil || len(live) != 1 {
				t.Fatalf("expected one live session, got %+v: %v", live, err)
			}
			got := live[0]
			want := slices.Concat(short.MessageIDs, long.MessageIDs[2:])
			lostScore := (keeper.Score == nil) != (got.Score == nil) || got.Score != nil && *got.Score != 4
			if got.ID != keeper.ID || lostScore || got.Metadata["turn"] != "second" ||
				!slices.Equal(got.MessageIDs, want) || !slices.Equal(got.Questions, long.Questions) ||
				!slices.Equal(got.ModelIDs, []string{"model-a", "model-b"}) || !slices.Equal(got.ToolIDs, []uint{3, 7, 8}) {
				t.Fatalf("lost keeper %d or provenance: %+v", keeper.ID, got)
			}
			var unknown dbmodel.Message
			if err := db.First(&unknown, long.MessageIDs[1]).Error; err != nil || unknown.ModelID != "" {
				t.Fatalf("shared message was modified: %+v, %v", unknown, err)
			}
		})
	}
}

// 第三轮预读时只有首轮的模型已知，分别固定插入和提交后回调的次序。
func TestDeduplicateCapturePreservesAdvancedKeeper(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"advanced", "second first", "third first", "two ratings"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			checkThreeTurns(t, order)
		})
	}
}

func checkThreeTurns(t *testing.T, order string) {
	t.Helper()
	db := newTestDB(t)
	rows, second, first := seedLateTurn(t, db)
	first.CreatedAt = time.Unix(1700000000, 0).UTC()
	first.Score, second.Score = second.Score, nil
	first.ClientUA = "original"
	if err := db.Create(first).Error; err != nil {
		t.Fatal(err)
	}
	second.MessageIDs[1] = first.MessageIDs[1]
	second.ModelIDs = []string{"model-a", "model-b"}
	extra := []*dbmodel.Message{
		lateMessage(enum.RoleAssistant, "B", ""), lateMessage(enum.RoleUser, "Q3", ""),
		lateMessage(enum.RoleAssistant, "C", "model-c"),
	}
	if err := db.Create(&extra).Error; err != nil {
		t.Fatal(err)
	}
	third := &dbmodel.Session{
		APIKeyID: 7, MessageIDs: slices.Concat(second.MessageIDs[:3], []uint{extra[0].ID, extra[1].ID, extra[2].ID}),
		ModelIDs: []string{"model-a", "model-c"}, ToolIDs: []uint{19}, Metadata: map[string]string{"turn": "third"},
		Questions: slices.Concat(second.Questions, []uint{extra[1].ID}),
	}
	if err := db.Create(second).Error; err != nil {
		t.Fatal(err)
	}
	known := []*dbmodel.Message{rows[0], rows[4], rows[2], rows[3]}
	if order == "advanced" {
		if n, _, err := repository.DeduplicateCapture(db, second, known); err != nil || n != 1 {
			t.Fatalf("second turn did not advance first: n=%d err=%v", n, err)
		}
	}
	if order == "two ratings" {
		score := 5
		third.Score = &score
	}
	if err := db.Create(third).Error; err != nil {
		t.Fatal(err)
	}
	evidence := map[*dbmodel.Session][]*dbmodel.Message{second: known, third: slices.Concat(known[:3], extra)}
	start, delayed := second, third
	if order == "third first" || order == "advanced" {
		start, delayed = third, second
	}
	n, touched, err := repository.DeduplicateCapture(db, start, evidence[start])
	if order == "two ratings" {
		var rated []dbmodel.Session
		if err != nil || db.Where("deleted_at = 0 AND score IS NOT NULL").Order("id").Find(&rated).Error != nil ||
			len(rated) != 2 || rated[0].ID != first.ID || rated[1].ID != third.ID || *rated[0].Score != 4 || *rated[1].Score != 5 {
			t.Fatalf("lost independent ratings: %+v, %v", rated, err)
		}
		return
	}
	wantIDs := []uint{first.ID, second.ID, third.ID}
	if order == "advanced" {
		wantIDs = []uint{first.ID, third.ID}
	}
	slices.Sort(touched)
	if err != nil || n != len(wantIDs)-1 || !slices.Equal(touched, wantIDs) {
		t.Fatalf("expected invalidation %v: n=%d touched=%v err=%v", wantIDs, n, touched, err)
	}
	if n, touched, err := repository.DeduplicateCapture(db, delayed, evidence[delayed]); err != nil || n != 0 || len(touched) != 0 {
		t.Fatalf("stale callback changed keeper: n=%d touched=%v err=%v", n, touched, err)
	}
	var live []dbmodel.Session
	if err := db.Where("deleted_at = 0").Find(&live).Error; err != nil || len(live) != 1 {
		t.Fatalf("expected one live session: %+v, %v", live, err)
	}
	got := live[0]
	if got.ID != first.ID || !got.CreatedAt.Equal(first.CreatedAt) || got.ClientUA != "original" ||
		got.Score == nil || *got.Score != 4 || got.Metadata["turn"] != "third" ||
		!slices.Equal(got.MessageIDs, slices.Concat(second.MessageIDs, third.MessageIDs[4:])) ||
		!slices.Equal(got.Questions, third.Questions) || !slices.Equal(got.ToolIDs, []uint{3, 7, 8, 19}) ||
		!slices.Equal(got.ModelIDs, []string{"model-a", "model-b", "model-c"}) {
		t.Fatalf("lost stable keeper %d or corrected snapshot: %+v", first.ID, got)
	}
}

func TestDeduplicateCaptureSkipsUnrelatedChain(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	rows, long, short := seedLateTurn(t, db)
	short.Score, long.Score = long.Score, nil
	long.MessageIDs[1] = short.MessageIDs[1]
	short.MessageIDs = slices.Clone(long.MessageIDs[:3])
	fork := &dbmodel.Session{APIKeyID: 7, ToolIDs: []uint{},
		MessageIDs: []uint{short.MessageIDs[0], short.MessageIDs[1], short.MessageIDs[0], long.MessageIDs[3]},
	}
	if err := db.Create(&[]*dbmodel.Session{short, long, fork}).Error; err != nil {
		t.Fatal(err)
	}
	n, touched, err := repository.DeduplicateCapture(db, fork, []*dbmodel.Message{rows[0], rows[4], rows[0], rows[3]})
	if err != nil || n != 0 || len(touched) != 0 {
		t.Fatalf("unrelated callback deleted another prefix: n=%d touched=%v err=%v", n, touched, err)
	}
}

func TestDeduplicateCaptureRejectsUnprovenPrefix(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{
		"other key", "different known models", "conflicting sources", "conflicting sources long last",
		"legacy conflict", "multiple continuations", "reasoning not text", "broken prefix", "both rated",
	} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			rows, long, short := seedLateTurn(t, db)
			last, messages := short, []*dbmodel.Message{rows[0], rows[4]}
			group := []*dbmodel.Session{long, short}
			switch scenario {
			case "both rated":
				short.Score = long.Score
			case "other key":
				long.APIKeyID = 8
			case "different known models", "conflicting sources", "conflicting sources long last", "legacy conflict":
				alt := lateMessage(enum.RoleAssistant, "A", "model-c")
				if scenario == "legacy conflict" {
					alt.CheckSum = vo.ComputeMessageChecksum(alt.Message, alt.ModelID, nil)
				}
				if err := db.Create(alt).Error; err != nil {
					t.Fatal(err)
				}
				if scenario == "different known models" {
					long.MessageIDs[1] = alt.ID
					long.ModelIDs = []string{"model-c", "model-b"}
					break
				}
				group = append(group, &dbmodel.Session{
					APIKeyID: 7, MessageIDs: []uint{short.MessageIDs[0], alt.ID}, ToolIDs: []uint{}, ModelIDs: []string{"model-c"},
				})
				if scenario == "conflicting sources long last" || scenario == "legacy conflict" {
					last, messages = long, rows[:4]
				}
			case "multiple continuations":
				fork := slices.Clone(long.MessageIDs)
				fork[2] = fork[0]
				group = append(group, &dbmodel.Session{APIKeyID: 7, MessageIDs: fork, ToolIDs: []uint{}})
			case "reasoning not text":
				thought := &vo.UnifiedMessage{Role: enum.RoleAssistant, ReasoningContent: "A"}
				alt := &dbmodel.Message{Message: thought, CheckSum: vo.ComputeStoredMessageChecksum(thought, "", 7)}
				if err := db.Create(alt).Error; err != nil {
					t.Fatal(err)
				}
				long.MessageIDs[1] = alt.ID
			case "broken prefix":
				short.MessageIDs = append(short.MessageIDs, short.MessageIDs[0])
				messages = append(messages, rows[0])
			}
			if err := db.Create(&group).Error; err != nil {
				t.Fatal(err)
			}
			n, touched, err := repository.DeduplicateCapture(db, last, messages)
			if err != nil || n != 0 || len(touched) != 0 {
				t.Fatalf("merged an unproven branch: n=%d touched=%v err=%v", n, touched, err)
			}
			var got dbmodel.Session
			if err := db.First(&got, long.ID).Error; err != nil || !slices.Equal(got.MessageIDs, long.MessageIDs) {
				t.Fatalf("unrelated history changed: %+v, %v", got, err)
			}
		})
	}
}

func TestDeduplicateCaptureDeletedSnapshot(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	rows, long, short := seedLateTurn(t, db)
	long.MessageIDs[1], rows[1] = short.MessageIDs[1], rows[4]
	long.DeletedAt = 1
	if err := db.Create(&[]*dbmodel.Session{short, long}).Error; err != nil {
		t.Fatal(err)
	}
	for _, messages := range [][]*dbmodel.Message{rows[:4], nil} {
		n, touched, err := repository.DeduplicateCapture(db, long, messages)
		if err != nil || n != 0 || len(touched) != 0 {
			t.Fatalf("deleted snapshot overwrote its prefix: n=%d touched=%v err=%v", n, touched, err)
		}
	}
}

func TestDeduplicateCaptureOnlyReplacesProvenPositions(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	rows, long, short := seedLateTurn(t, db)
	q, unknown, q2, b := long.MessageIDs[0], long.MessageIDs[1], long.MessageIDs[2], long.MessageIDs[3]
	known := short.MessageIDs[1]
	long.MessageIDs = []uint{q, q2, unknown, q, unknown, q2, b}
	short.MessageIDs = []uint{q, q2, known}
	if err := db.Create(&[]*dbmodel.Session{long, short}).Error; err != nil {
		t.Fatal(err)
	}
	n, _, err := repository.DeduplicateCapture(db, short, []*dbmodel.Message{rows[0], rows[2], rows[4]})
	if err != nil || n != 1 {
		t.Fatalf("did not repair later assistant: n=%d err=%v", n, err)
	}
	var got dbmodel.Session
	want := []uint{q, q2, known, q, unknown, q2, b}
	if err := db.First(&got, long.ID).Error; err != nil || !slices.Equal(got.MessageIDs, want) {
		t.Fatalf("wrong replacements: got %v want %v, %v", got.MessageIDs, want, err)
	}
}

func TestDeduplicateCaptureBoundsForkQueries(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	rows, long, short := seedLateTurn(t, db)
	replies := make([]*dbmodel.Message, constant.SessionHistoryBatch+20)
	for i := range replies {
		replies[i] = lateMessage(enum.RoleAssistant, strconv.Itoa(i), "other")
	}
	if err := db.CreateInBatches(&replies, 100).Error; err != nil {
		t.Fatal(err)
	}
	group := []*dbmodel.Session{long, short}
	for _, reply := range replies {
		group = append(group, &dbmodel.Session{
			APIKeyID: 7, MessageIDs: []uint{short.MessageIDs[0], reply.ID}, ToolIDs: []uint{},
		})
	}
	if err := db.CreateInBatches(&group, 100).Error; err != nil {
		t.Fatal(err)
	}
	var queries, maxParams int
	err := db.Callback().Query().After("gorm:query").Register("test:message-params", func(tx *gorm.DB) {
		if tx.Statement.Table == "messages" {
			queries++
			maxParams = max(maxParams, len(tx.Statement.Vars))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := repository.DeduplicateCapture(db, long, rows[:4])
	if err != nil || n != 1 {
		t.Fatalf("lost matching branch: n=%d err=%v", n, err)
	}
	// FindInBatches 还可能在 IN 以外绑定 LIMIT 和游标两个参数。
	if maxParams > constant.SessionHistoryBatch+2 || queries < 2 || queries >= len(replies) {
		t.Fatalf("unbounded message queries: queries=%d max parameters=%d", queries, maxParams)
	}
}
