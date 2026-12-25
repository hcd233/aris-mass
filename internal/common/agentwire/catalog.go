package agentwire

import (
	"time"

	"github.com/hcd233/aris-mass/internal/common/ierr"
)

type RegisterInput struct {
	BootID          string `json:"bootId"`
	Name            string `json:"name"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion"`
}

type RegisterResult struct {
	MachineID        string           `json:"machineId"`
	ServerTime       time.Time        `json:"serverTime"`
	HeartbeatSeconds int              `json:"heartbeatSeconds"`
	OfflineSeconds   int              `json:"offlineSeconds"`
	CatalogRevisions map[string]int64 `json:"catalogRevisions"`
}

type ReportInput struct {
	BootID         string        `json:"bootId"`
	Harness        string        `json:"harness"`
	Status         string        `json:"status"`
	Version        string        `json:"version"`
	Capabilities   []string      `json:"capabilities"`
	BaseRevision   int64         `json:"baseRevision"`
	Generation     int64         `json:"generation"`
	Part           int           `json:"part"`
	Parts          int           `json:"parts"`
	Workspaces     []Workspace   `json:"workspaces"`
	Sessions       []Session     `json:"sessions"`
	ModelSelection bool          `json:"modelSelection,omitempty"`
	Models         []ModelOption `json:"models,omitempty"`
}

type ReportResult struct {
	Generation int64 `json:"generation"`
	NextPart   int   `json:"nextPart"`
	Committed  bool  `json:"committed"`
}

type Workspace struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
	Available   bool   `json:"available"`
}

type Session struct {
	WorkspaceID  string    `json:"workspaceId"`
	SessionID    string    `json:"sessionId"`
	Title        string    `json:"title"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Busy         bool      `json:"busy"`
	Capabilities []string  `json:"capabilities"`
	ModelKey     string    `json:"modelKey,omitempty"`
	Effort       string    `json:"effort,omitempty"`
	FollowNative bool      `json:"followNative,omitempty"`
	NativeEffort bool      `json:"nativeEffort,omitempty"` // 仅由服务端从成功的 Web 选择生成。
}

type OfflineInput struct {
	BootID string `json:"bootId"`
}

type OfflineResult struct {
	Offline bool `json:"offline"`
}

type MachineList struct {
	Machines []Machine `json:"machines"`
}

type Machine struct {
	MachineID       string        `json:"machineId"`
	Name            string        `json:"name"`
	OS              string        `json:"os"`
	Arch            string        `json:"arch"`
	Version         string        `json:"version"`
	ProtocolVersion int           `json:"protocolVersion,omitempty"`
	Online          bool          `json:"online"`
	LastSeenAt      time.Time     `json:"lastSeenAt"`
	Harnesses       []Harness     `json:"harnesses"`
	ActiveTasks     []TaskSummary `json:"activeTasks"`
}

type Harness struct {
	Harness        string   `json:"harness"`
	Version        string   `json:"version"`
	Status         string   `json:"status"`
	Capabilities   []string `json:"capabilities"`
	CatalogID      string   `json:"catalogId"`
	Parts          int      `json:"parts"`
	WorkspaceCount int      `json:"workspaceCount"`
	SessionCount   int      `json:"sessionCount"`
}

type CatalogPage struct {
	CatalogID      string        `json:"catalogId"`
	Part           int           `json:"part"`
	Parts          int           `json:"parts"`
	Workspaces     []Workspace   `json:"workspaces"`
	Sessions       []Session     `json:"sessions"`
	ModelSelection bool          `json:"modelSelection,omitempty"`
	Models         []ModelOption `json:"models,omitempty"`
}

func (r *RegisterInput) UnmarshalJSON(data []byte) error {
	type body RegisterInput
	return decodeStrict(data, (*body)(r))
}

func (r *ReportInput) UnmarshalJSON(data []byte) error {
	type body ReportInput
	var v body
	fields, err := decodeFields(data, &v, fieldBaseRevision, fieldPart)
	if err != nil || hasEmpty(fields["models"], fields["modelSelection"]) {
		return ierr.ErrBadRequest
	}
	*r = ReportInput(v)
	return nil
}

func (s *Session) UnmarshalJSON(data []byte) error {
	type body Session
	var v body
	fields, err := decodeFields(data, &v)
	if err != nil || hasEmpty(fields["modelKey"], fields["effort"], fields["followNative"]) {
		return ierr.ErrBadRequest
	}
	if fields["nativeEffort"] != nil && (!v.NativeEffort || v.ModelKey == "" || v.Effort != "" || v.FollowNative) {
		return ierr.ErrBadRequest
	}
	*s = Session(v)
	return nil
}

func (r *OfflineInput) UnmarshalJSON(data []byte) error {
	type body OfflineInput
	return decodeStrict(data, (*body)(r))
}
