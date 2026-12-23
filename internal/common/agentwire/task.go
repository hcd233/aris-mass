package agentwire

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

type PollInput struct {
	BootID        string   `json:"bootId"`
	PollID        string   `json:"pollId"`
	Capacity      int      `json:"capacity"`
	ActiveTaskIDs []string `json:"activeTaskIds"`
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
	TaskID      string `json:"taskId"`
	Action      string `json:"action"`
	MachineID   string `json:"machineId"`
	Harness     string `json:"harness"`
	WorkspaceID string `json:"workspaceId"`
	SessionID   string `json:"sessionId,omitempty"`
	Text        string `json:"text,omitempty"`
	Title       string `json:"title,omitempty"`
	Before      string `json:"before,omitempty"`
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

// UnmarshalJSON 拒绝显式传入空串或 null 的可选字段，避免它们被误判为缺省。
func (in *TaskInput) UnmarshalJSON(data []byte) error {
	type body TaskInput
	var v body
	if err := decodeStrict(data, &v); err != nil {
		return err
	}
	var fields map[string]sonic.NoCopyRawMessage
	if sonic.Unmarshal(data, &fields) != nil || fields == nil {
		return ierr.ErrBadRequest
	}
	if strings.IndexFunc(v.Title, unicode.IsControl) >= 0 {
		return ierr.ErrBadRequest
	}
	v.Title = strings.TrimSpace(v.Title)
	if fields["title"] != nil && v.Title == "" || fields["before"] != nil && v.Before == "" ||
		fields["sessionId"] != nil && v.SessionID == "" || fields["text"] != nil && v.Text == "" {
		return ierr.ErrBadRequest
	}
	*in = TaskInput(v)
	return nil
}
