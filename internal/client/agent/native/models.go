package native

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
)

// Model 以可发布的选项对应一个本机调用标识；原生对象和认证配置不进入此结构。
type Model struct {
	Option      wire.ModelOption
	Provider    string `json:"-"`
	ID          string `json:"-"`
	FixedEffort string `json:"-"` // 原生写入、不可调的固定档位；不能由空档位列表推断。
}

func ModelKey(harness, provider, id string) string {
	return tupleID(harness, provider, id)
}

func (m Model) Valid(harness string) bool {
	if strings.TrimSpace(m.ID) == emptyField || !m.Option.Valid() || m.Option.Key != ModelKey(harness, m.Provider, m.ID) {
		return false
	}
	if slices.ContainsFunc(m.Option.Efforts, secretText.MatchString) {
		return false
	}
	for _, value := range []string{m.ID, m.Provider} {
		if !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= firstByte {
			return false
		}
	}
	return SafeModelName(m.Option.Name) != emptyField && (m.Option.Provider == emptyField || SafeModelName(m.Option.Provider) != emptyField)
}

// Selection 仅投影已确认的会话设置。即使模型已下架，也不能擅自改成默认值。
func (s Session) Selection() (key, effort string) {
	if !wire.ValidID(s.ModelKey) || !wire.ValidSelection(s.ModelKey, s.Effort, false) || secretText.MatchString(s.Effort) {
		return emptyField, emptyField
	}
	return s.ModelKey, s.Effort
}

// SafeModelName 拒绝不安全的目录和改派展示名，不把改派原因写进终态。
func SafeModelName(name string) string {
	if !wire.ValidModelName(name) {
		return emptyField
	}
	if text, redacted, _ := SafeDetail(name); redacted || text != name {
		return emptyField
	}
	return name
}

func (t Target) matchesSelection(in wire.TaskInput) bool {
	if t.Model == nil {
		return in.ModelKey == emptyField && t.Effort == emptyField
	}
	m := t.Model
	return m.Valid(t.Harness) && m.Option.Key == in.ModelKey && t.Effort == in.Effort &&
		(t.Effort == emptyField || slices.Contains(m.Option.Efforts, t.Effort))
}

// CheckModel 在目标进程内重验已选绑定和档位。枚举失败传 nil；不覆盖本机时不用枚举。
func (t Target) CheckModel(models []Model) error {
	if t.Model == nil {
		return nil
	}
	var found bool
	for _, m := range models {
		if m.Option.Key != t.Model.Option.Key {
			continue
		}
		if found || m.ID != t.Model.ID || m.Provider != t.Model.Provider || !m.Valid(t.Harness) {
			return ErrTargetChanged
		}
		if t.Effort != emptyField && !slices.Contains(m.Option.Efforts, t.Effort) {
			return ErrTargetChanged
		}
		found = true
	}
	if !found {
		return ErrTargetChanged
	}
	return nil
}
