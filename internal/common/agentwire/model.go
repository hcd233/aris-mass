package agentwire

import (
	"regexp"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ModelOption 只包含可展示的目录字段，原生调用标识由本机解析。
type ModelOption struct {
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	Provider      string   `json:"provider,omitempty"`
	Efforts       []string `json:"efforts"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	IsDefault     bool     `json:"isDefault,omitempty"`
}

var modelToken = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// ValidSelection 仅检查设置格式；模型与档位成员关系取决于目标的完整清单。
func ValidSelection(key, effort string, followNative bool) bool {
	if key == "" {
		return effort == ""
	}
	return !followNative && modelToken.MatchString(key) && (effort == "" || modelToken.MatchString(effort))
}

func ValidModelName(name string) bool {
	return ValidTitle(name) && strings.TrimSpace(name) == name && !strings.Contains(name, schemeSeparator)
}

func (m ModelOption) Valid() bool {
	if !modelToken.MatchString(m.Key) || !ValidModelName(m.Name) || m.Efforts == nil {
		return false
	}
	if m.Provider != "" && !ValidModelName(m.Provider) {
		return false
	}
	seen := make(map[string]bool, len(m.Efforts))
	for _, effort := range m.Efforts {
		if seen[effort] || !modelToken.MatchString(effort) {
			return false
		}
		seen[effort] = true
	}
	return m.DefaultEffort == "" || seen[m.DefaultEffort]
}

func (m *ModelOption) UnmarshalJSON(data []byte) error {
	type body ModelOption
	var v body
	fields, err := decodeFields(data, &v)
	if err != nil || hasEmpty(fields["provider"], fields["defaultEffort"], fields["isDefault"], fields["efforts"]) {
		return ierr.ErrBadRequest
	}
	*m = ModelOption(v)
	return nil
}
