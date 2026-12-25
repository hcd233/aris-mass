package native

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

var (
	ErrTargetChanged = ierr.New(ierr.ErrDataNotExists, enum.AgentReasonTargetChanged)
	ErrUnsupported   = ierr.New(ierr.ErrBadRequest, enum.AgentReasonUnsupported)
	ErrBusy          = ierr.New(ierr.ErrResourceLocked, enum.AgentReasonBusy)
)

// Target 绑定执行时必须复核的本机句柄。创建会话时不带原生 ID 或文件。
type Target struct {
	Adapter      Adapter     `json:"-"`
	MachineID    string      `json:"-"`
	Harness      string      `json:"-"`
	Binary       string      `json:"-"`
	BinaryInfo   os.FileInfo `json:"-"`
	CWD          string      `json:"-"`
	RecordedCWD  string      `json:"-"`
	DirInfo      os.FileInfo `json:"-"`
	NativeID     string      `json:"-"`
	File         string      `json:"-"`
	FileInfo     os.FileInfo `json:"-"`
	Busy         bool        `json:"-"`
	Capabilities []string    `json:"-"`
	// Model 为 nil 表示不覆盖本机设置。发出提示词前用目标进程的目录调用 CheckModel。
	Model  *Model `json:"-"`
	Effort string `json:"-"`
	// RecordRoutedModel 只回送本轮已确认的改派展示名，在 Run 内与 emit 串行调用。
	RecordRoutedModel func(string) `json:"-"`
	// RecordCreate 只隔离 Pi 首次落盘路径，不将其作为可执行句柄。
	RecordCreate func(string) `json:"-"`
	// RecordWrite 只接收适配器已回读验证的原会话文件快照。
	RecordWrite func(os.FileInfo) `json:"-"`
}

func WorkspaceID(harness, canonicalCWD string) string {
	return tupleID(harness, canonicalCWD)
}

// SessionID 用于扫描、bound 和 done，避免因标题或重启改变会话身份。
func SessionID(harness, workspaceID, nativeID string) string {
	return tupleID(harness, workspaceID, nativeID)
}

func tupleID(parts ...string) string {
	var data []byte
	for _, s := range parts {
		data = binary.BigEndian.AppendUint64(data, uint64(len(s)))
		data = append(data, s...)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Check 在启动程序或读写前复核元组、能力与文件身份。原生头部由适配器复核。
func (t Target) Check(in wire.TaskInput) error {
	if !in.Valid() {
		return ErrUnsupported
	}
	if in.MachineID != t.MachineID || in.Harness != t.Harness || in.WorkspaceID != WorkspaceID(t.Harness, t.CWD) {
		return ErrTargetChanged
	}
	if !t.matchesSelection(in) {
		return ErrTargetChanged
	}
	if in.Action == enum.AgentActionCreate {
		if t.NativeID != emptyField || t.File != emptyField {
			return ErrTargetChanged
		}
	} else if t.NativeID == emptyField || in.SessionID != SessionID(t.Harness, in.WorkspaceID, t.NativeID) {
		return ErrTargetChanged
	}
	if t.Busy && in.Action != enum.AgentActionHistory {
		return ErrBusy
	}
	if !slices.Contains(t.Capabilities, in.Action) {
		return ErrUnsupported
	}
	if !t.sameDirectory(in.Action) || !sameFile(t.Binary, t.BinaryInfo, true) {
		return ErrTargetChanged
	}
	if t.Harness == enum.AgentHarnessPi && t.NativeID != emptyField && !t.CheckFile() {
		return ErrTargetChanged
	}
	return nil
}

// CheckFile 只接受读取会话头部时的同一个普通文件。
func (t Target) CheckFile() bool {
	return sameFile(t.File, t.FileInfo, false)
}

func (t Target) sameDirectory(action string) bool {
	if t.DirInfo == nil {
		return action == enum.AgentActionHistory
	}
	current, err := os.Lstat(t.CWD)
	if err != nil || !current.IsDir() || !os.SameFile(current, t.DirInfo) {
		return false
	}
	if t.RecordedCWD == emptyField || t.RecordedCWD == t.CWD {
		return true
	}
	// 真实目录仍在时，原生记录里的符号链接也可能已改指其他目录。
	source, err := os.Stat(t.RecordedCWD)
	return err == nil && os.SameFile(source, current)
}

func sameFile(path string, before os.FileInfo, executable bool) bool {
	if before == nil || !filepath.IsAbs(path) {
		return false
	}
	current, err := os.Lstat(path)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(current, before) {
		return false
	}
	if executable && current.Mode().Perm()&executableBits == noPermissions {
		return false
	}
	return current.Size() == before.Size() && current.ModTime().Equal(before.ModTime())
}
