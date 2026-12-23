package agentwire

import "time"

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
	BootID       string      `json:"bootId"`
	Harness      string      `json:"harness"`
	Status       string      `json:"status"`
	Version      string      `json:"version"`
	Capabilities []string    `json:"capabilities"`
	BaseRevision int64       `json:"baseRevision"`
	Generation   int64       `json:"generation"`
	Part         int         `json:"part"`
	Parts        int         `json:"parts"`
	Workspaces   []Workspace `json:"workspaces"`
	Sessions     []Session   `json:"sessions"`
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
	MachineID   string        `json:"machineId"`
	Name        string        `json:"name"`
	OS          string        `json:"os"`
	Arch        string        `json:"arch"`
	Version     string        `json:"version"`
	Online      bool          `json:"online"`
	LastSeenAt  time.Time     `json:"lastSeenAt"`
	Harnesses   []Harness     `json:"harnesses"`
	ActiveTasks []TaskSummary `json:"activeTasks"`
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
	CatalogID  string      `json:"catalogId"`
	Part       int         `json:"part"`
	Parts      int         `json:"parts"`
	Workspaces []Workspace `json:"workspaces"`
	Sessions   []Session   `json:"sessions"`
}

func (r *RegisterInput) UnmarshalJSON(data []byte) error {
	type body RegisterInput
	return decodeStrict(data, (*body)(r))
}

func (r *ReportInput) UnmarshalJSON(data []byte) error {
	type body ReportInput
	return decodeStrict(data, (*body)(r), fieldBaseRevision, fieldPart)
}

func (r *OfflineInput) UnmarshalJSON(data []byte) error {
	type body OfflineInput
	return decodeStrict(data, (*body)(r))
}
