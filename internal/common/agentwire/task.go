package agentwire

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
	"github.com/google/uuid"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

type PollInput struct {
	BootID        string   `json:"bootId"`
	PollID        string   `json:"pollId"`
	Capacity      int      `json:"capacity"`
	ActiveTaskIDs []string `json:"activeTaskIds"`
	ReceiptOnly   bool     `json:"receiptOnly,omitempty"`
}

type PollResult struct {
	Task             *TaskInput       `json:"task"`
	ServerTime       time.Time        `json:"serverTime"`
	Leases           []Lease          `json:"leases"`
	CatalogRevisions map[string]int64 `json:"catalogRevisions"`
}

type Lease struct {
	TaskID      string `json:"taskId"`
	RemainingMs int64  `json:"remainingMs"`
}

type TaskInput struct {
	TaskID       string `json:"taskId"`
	Action       string `json:"action"`
	MachineID    string `json:"machineId"`
	Harness      string `json:"harness"`
	WorkspaceID  string `json:"workspaceId"`
	SessionID    string `json:"sessionId,omitempty"`
	Text         string `json:"text,omitempty"`
	Title        string `json:"title,omitempty"`
	Before       string `json:"before,omitempty"`
	ModelKey     string `json:"modelKey,omitempty"`
	Effort       string `json:"effort,omitempty"`
	FollowNative bool   `json:"followNative,omitempty"`
}

// Valid 对提交端与本机执行端使用同一动作字段白名单，目标权限和租约另行检查。
func (in TaskInput) Valid() bool {
	isKnown := in.Harness == enum.AgentHarnessCodex || in.Harness == enum.AgentHarnessPi
	if !isKnown || !ValidTaskID(in.TaskID) || !ValidID(in.MachineID) || !ValidID(in.WorkspaceID) {
		return false
	}
	if in.Title != "" && !ValidTitle(in.Title) {
		return false
	}
	if in.Before != "" && (in.Action != enum.AgentActionHistory || !ValidBefore(in.Before)) {
		return false
	}
	generates := in.Action == enum.AgentActionCreate || in.Action == enum.AgentActionSend
	if !generates && (in.ModelKey != "" || in.Effort != "" || in.FollowNative) {
		return false
	}
	if !ValidSelection(in.ModelKey, in.Effort, in.FollowNative) {
		return false
	}
	if in.Action == enum.AgentActionCreate {
		return in.SessionID == "" && in.validUserEvent()
	}
	if !ValidID(in.SessionID) {
		return false
	}
	switch in.Action {
	case enum.AgentActionHistory, enum.AgentActionArchive:
		return in.Text == "" && in.Title == ""
	case enum.AgentActionSend:
		return in.Title == "" && in.validUserEvent()
	case enum.AgentActionRename:
		return in.Text == "" && in.Title != ""
	default:
		return false
	}
}

func ValidTaskID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && len(s) == uuidLength && id.Version() == randomUUIDVersion && id.Variant() == uuid.RFC4122
}

func ValidBefore(s string) bool {
	return !strings.ContainsAny(s, pathSeparators) && strings.TrimSpace(s) != "" &&
		utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// 两端都用 taskId 标识本轮输入。按最长的 UTC 时间戳和队列分隔符预留预算，
// 以免任务已受理才发现转义后的正文无法装入单个事件。
func (in TaskInput) validUserEvent() bool {
	if !ValidPrompt(in.Text) {
		return false
	}
	at := time.Unix(0, 1).UTC()
	frame := StreamEvent{TaskID: in.TaskID, Event: Event{
		Seq: constant.AgentMaxEventRecords, Type: enum.AgentEventUser, MessageID: in.TaskID, Text: in.Text, CreatedAt: &at,
	}}
	data, err := frame.MarshalJSON()
	return err == nil && len(data)+1+constant.AgentEventReserve <= constant.AgentMaxPageBytes
}

func ValidPrompt(s string) bool {
	return len(s) <= maxTextBytes && utf8.ValidString(s) && strings.TrimSpace(s) != ""
}

func ValidTitle(title string) bool {
	trimmed := strings.TrimSpace(title)
	return trimmed != "" && utf8.ValidString(title) && utf8.RuneCountInString(trimmed) <= maxTitleRunes &&
		strings.IndexFunc(title, unicode.IsControl) < 0
}

func ValidID(id string) bool {
	if len(id) != digestLength {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

type TaskSummary struct {
	TaskID      string    `json:"taskId"`
	Action      string    `json:"action"`
	MachineID   string    `json:"machineId"`
	Harness     string    `json:"harness"`
	WorkspaceID string    `json:"workspaceId"`
	SessionID   string    `json:"sessionId,omitempty"`
	State       string    `json:"state"`
	LastSeq     int64     `json:"lastSeq"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Reason      string    `json:"reason,omitempty"`
}

type TaskResult struct {
	Task *TaskSummary `json:"task"`
}

func (r *PollInput) UnmarshalJSON(data []byte) error {
	type body PollInput
	return decodeStrict(data, (*body)(r), fieldCapacity)
}

type CatalogQuery struct {
	MachineID string `query:"machineId" required:"true"`
	Harness   string `query:"harness" required:"true"`
	CatalogID string `query:"catalogId" required:"true"`
	Part      int    `query:"part" minimum:"0" required:"true"`
}

type Target struct {
	MachineID   string `query:"machineId" required:"true" json:"machineId"`
	Harness     string `query:"harness" required:"true" json:"harness"`
	WorkspaceID string `query:"workspaceId" required:"true" json:"workspaceId"`
	SessionID   string `query:"sessionId" required:"true" json:"sessionId"`
}

type StreamQuery struct {
	ID    string `query:"id" required:"true"`
	After int64  `query:"after" minimum:"0"`
}

var strictJSON = sonic.Config{
	DisallowUnknownFields: true, CaseSensitive: true, UseUnicodeErrors: true, ValidateString: true,
}.Froze()

func decodeStrict[T any](data []byte, dst *T, requiredNumbers ...string) error {
	var value T
	if !utf8.Valid(data) || strictJSON.Unmarshal(data, &value) != nil {
		return ierr.ErrBadRequest
	}
	// 数值字段解码后无法区分缺省、null 和合法的零值。
	for _, key := range requiredNumbers {
		node, err := sonic.Get(data, key)
		if err != nil || node.TypeSafe() != ast.V_NUMBER {
			return ierr.ErrBadRequest
		}
	}
	*dst = value
	return nil
}

// 保留键的存在性，避免可选字段的空值或 null 被反序列化为缺省值。
func decodeFields[T any](data []byte, dst *T, numbers ...string) (map[string]sonic.NoCopyRawMessage, error) {
	if err := decodeStrict(data, dst, numbers...); err != nil {
		return nil, err
	}
	var fields map[string]sonic.NoCopyRawMessage
	if sonic.Unmarshal(data, &fields) != nil || fields == nil {
		return nil, ierr.ErrBadRequest
	}
	return fields, nil
}

func hasEmpty(values ...sonic.NoCopyRawMessage) bool {
	for _, value := range values {
		switch string(value) {
		case jsonNull, jsonEmptyString:
			return true
		}
	}
	return false
}

// UnmarshalJSON 拒绝显式传入空串或 null 的可选字段，避免它们被误判为缺省。
func (in *TaskInput) UnmarshalJSON(data []byte) error {
	type body TaskInput
	var v body
	fields, err := decodeFields(data, &v)
	if err != nil {
		return err
	}
	if strings.IndexFunc(v.Title, unicode.IsControl) >= 0 {
		return ierr.ErrBadRequest
	}
	v.Title = strings.TrimSpace(v.Title)
	if fields["title"] != nil && v.Title == "" || fields["followNative"] != nil && !v.FollowNative ||
		hasEmpty(fields["sessionId"], fields["before"], fields["text"], fields["modelKey"], fields["effort"]) {
		return ierr.ErrBadRequest
	}
	*in = TaskInput(v)
	return nil
}
