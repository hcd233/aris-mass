package pi

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/agent/native"
	wire "github.com/hcd233/aris-mass/internal/common/agentwire"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

// Pi 1.6.1 的映射区分缺省和显式 null；不要把原生模型的配置投影到清单。
type model struct {
	ID        string             `json:"id"`
	Provider  string             `json:"provider"`
	Name      string             `json:"name"`
	Hidden    bool               `json:"hidden"`
	Input     []string           `json:"input"`
	Reasoning *bool              `json:"reasoning"`
	Mapping   map[string]*string `json:"thinkingLevelMap"`
}

func (m model) matches(binding *native.Model) bool {
	return m.ID == binding.ID && m.Provider == binding.Provider
}

func (m model) efforts() []string {
	levels := []string{}
	if m.Reasoning == nil || !*m.Reasoning {
		return levels
	}
	for level := range strings.FieldsSeq(levelOrder) {
		mapped, exists := m.Mapping[level]
		if exists && mapped == nil || !exists && (level == xhigh || level == maxLevel) {
			continue
		}
		levels = append(levels, level)
	}
	return levels
}

func (r *rpc) models(ctx context.Context) ([]native.Model, error) {
	data, err := r.call(ctx, command{Type: getModels}, nil)
	if err != nil {
		return nil, err
	}
	if data.Models == nil {
		return nil, native.ErrNative
	}
	out := make([]native.Model, emptyList, len(data.Models))
	seen := make(map[string]bool, len(data.Models))
	for _, m := range data.Models {
		key := native.ModelKey(enum.AgentHarnessPi, m.Provider, m.ID)
		if strings.TrimSpace(m.Provider) == emptyField || strings.TrimSpace(m.ID) == emptyField || seen[key] {
			return nil, native.ErrNative
		}
		seen[key] = true
		if m.Hidden || m.Input != nil && !slices.Contains(m.Input, textKind) {
			continue
		}
		option := wire.ModelOption{Key: key, Name: m.Name, Provider: native.SafeModelName(m.Provider), Efforts: m.efforts()}
		binding := native.Model{Provider: m.Provider, ID: m.ID, Option: option}
		if m.Reasoning != nil && !*m.Reasoning {
			binding.FixedEffort = off
		}
		if binding.Valid(enum.AgentHarnessPi) {
			out = append(out, binding)
		}
	}
	return out, nil
}

// 固定档位取决于本轮模型表，只修改本轮上报副本，保留增量索引里的原生设置。
func omitFixedEfforts(out *native.Snapshot) {
	fixed := map[string]string{}
	for _, model := range out.Models {
		if model.FixedEffort != emptyField {
			fixed[model.Option.Key] = model.FixedEffort
		}
	}
	for i := range out.Sessions {
		s := &out.Sessions[i]
		if s.Effort != emptyField && s.Effort == fixed[s.ModelKey] {
			s.Effort = emptyField
		}
	}
}

// 扫描不切换模型，仅用当前进程的实际档位收窄已声明的映射。
func (r *rpc) checkCurrent(ctx context.Context, current *model, models []native.Model) []native.Model {
	if current == nil {
		return models
	}
	for i := range models {
		if !current.matches(&models[i]) {
			continue
		}
		data, err := r.call(ctx, command{Type: getLevels}, nil)
		if err != nil || len(data.Levels) == emptyList {
			return nil
		}
		option := &models[i].Option
		option.Efforts = slices.DeleteFunc(option.Efforts, func(level string) bool {
			return !slices.Contains(data.Levels, level)
		})
		break
	}
	return models
}

func (op *operation) selectModel(ctx context.Context, r *rpc) error {
	models, err := r.models(ctx)
	if errors.Is(err, native.ErrApprovalRequired) {
		return err
	}
	if err := op.target.CheckModel(models); err != nil {
		return err
	}
	if err := op.target.Check(op.input); err != nil {
		return err
	}
	selected := op.target.Model
	switching := !op.state.Model.matches(selected)
	if switching {
		cmd := command{Type: setModel, Provider: selected.Provider, ModelID: selected.ID}
		if _, err := r.call(ctx, cmd, nil); err != nil {
			return selectionError(err)
		}
	}
	data, err := r.call(ctx, command{Type: getLevels}, nil)
	level := op.target.Effort
	if err != nil || len(data.Levels) == emptyList || level != emptyField && !slices.Contains(data.Levels, level) {
		return selectionError(err)
	}
	// 换模型可能自动钳制档位，此时旧档位不再能证明当前设置。
	setting := level != emptyField && (switching || level != op.state.Level)
	if setting {
		if _, err := r.call(ctx, command{Type: setLevel, Level: level}, nil); err != nil {
			return selectionError(err)
		}
	}
	return op.confirmModel(ctx, r, switching, data.Levels)
}

func (op *operation) confirmModel(ctx context.Context, r *rpc, switching bool, levels []string) error {
	state, err := r.state(ctx)
	if err != nil || state.Model == nil || !state.Model.matches(op.target.Model) {
		return selectionError(err)
	}
	if state.ID != op.state.ID || state.File != op.state.File || *state.Count != *op.state.Count {
		return native.ErrTargetChanged
	}
	level := op.target.Effort
	if !slices.Contains(levels, state.Level) || level != emptyField && level != state.Level {
		return native.ErrTargetChanged
	}
	setting := level != emptyField && level != op.state.Level
	op.state = state
	if switching || setting {
		op.switching, op.levels = switching, levels
	}
	if op.levels != nil && op.before.FileInfo != nil && !op.target.CheckFile() {
		saved, err := op.persisted(ctx)
		if err != nil || !op.confirmedAppend(saved, saved.leaf, emptyList) {
			return native.ErrTargetChanged
		}
		op.target.FileInfo, op.before = saved.FileInfo, saved
		op.levels = nil
	}
	if err := op.target.Check(op.input); err != nil {
		return err
	}
	return op.verifyFile()
}

func selectionError(err error) error {
	if errors.Is(err, native.ErrApprovalRequired) || errors.Is(err, native.ErrBusy) {
		return err
	}
	return native.ErrTargetChanged
}

// 本轮用户消息之前以最后一次设置为准（允许切换自动钳制后再显式设置），
// 其后任何相悖的设置都不能作为已选模型成功返回，即使不需要 RecordWrite。
func (op *operation) checkWrittenSettings(saved *session) error {
	if op.target.Model == nil {
		return nil
	}
	base := op.before.leaf
	if op.input.Action == enum.AgentActionCreate {
		// 二次回读不能只看新标题之后的记录，先前落盘的本轮设置也必须仍然一致。
		base = emptyField
	}
	var beforeUser, haveModel, haveLevel bool
	for id := saved.leaf; id != base && id != emptyField; {
		n := saved.nodes[id]
		if n.visible.Role == roleUser {
			beforeUser = true
		}
		if n.kind == modelChange && !haveModel {
			if n.modelKey != op.input.ModelKey {
				return native.ErrTargetChanged
			}
			haveModel = beforeUser
		}
		if n.kind == thinkingChange && !haveLevel {
			if n.level != op.state.Level {
				return native.ErrTargetChanged
			}
			haveLevel = beforeUser
		}
		id = n.parent
	}
	return nil
}

// 仅接受原文件、原叶之后的本次模型变更及可选的自动/显式档位变更。
// 其余新增条目（包括旁支）或前缀改写都不能成为 prompt 的新基线。
func (op *operation) confirmedAppend(saved *session, leaf string, messages int) bool {
	if leaf == op.before.leaf {
		return messages > emptyList && saved.appended(op.before, messages)
	}
	// 设置可能单独落盘，也可能紧邻用户消息一起落盘；同一操作只能确认一次。
	if op.levels == nil {
		return false
	}
	var changes int
	if n := saved.nodes[leaf]; leaf != op.before.leaf && n.kind == thinkingChange {
		if n.level != op.state.Level {
			return false
		}
		leaf, changes = n.parent, changes+changeStep
		if auto := saved.nodes[leaf]; op.switching && op.target.Effort != emptyField && leaf != op.before.leaf &&
			auto.kind == thinkingChange && slices.Contains(op.levels, auto.level) && auto.level != n.level {
			leaf, changes = auto.parent, changes+changeStep
		}
	}
	if op.switching {
		n := saved.nodes[leaf]
		if n.kind != modelChange || n.modelKey != op.input.ModelKey {
			return false
		}
		leaf, changes = n.parent, changes+changeStep
	}
	return changes > emptyList && leaf == op.before.leaf && saved.appended(op.before, messages+changes)
}
