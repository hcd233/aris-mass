package model

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ─── OpenCode ───

// opencodeModel OpenCode 单模型配置
type opencodeModel struct {
	Name        string                     `json:"name"`
	Attachment  bool                       `json:"attachment,omitempty"`
	Reasoning   bool                       `json:"reasoning,omitempty"`
	Variants    map[string]opencodeVariant `json:"variants,omitempty"`
	Modalities  *modalitiesSpec            `json:"modalities,omitempty"`
	Cost        *opencodeCost              `json:"cost,omitempty"`
	Limit       limitSpec                  `json:"limit"`
	Temperature bool                       `json:"temperature"`
	ToolCall    bool                       `json:"tool_call"`
}

// opencodeVariant OpenCode 模型变体：按档位传 reasoningEffort，或禁用内置变体
type opencodeVariant struct {
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	Disabled        bool   `json:"disabled,omitempty"`
}

// toOpenCodeVariants 推理强度档位 → OpenCode 变体：每档一个变体，
// 内置变体中不受模型支持的显式禁用（否则 OpenCode 会提供模型不认的档位）；未配置返回 nil。
func toOpenCodeVariants(efforts []string) map[string]opencodeVariant {
	if len(efforts) == 0 {
		return nil
	}
	variants := lo.SliceToMap(efforts, func(e string) (string, opencodeVariant) {
		return e, opencodeVariant{ReasoningEffort: e}
	})
	for _, builtin := range constant.ClientModelOpenCodeBuiltinVariants {
		if _, ok := variants[builtin]; !ok {
			variants[builtin] = opencodeVariant{Disabled: true}
		}
	}
	return variants
}

// opencodeCost OpenCode 模型单价（USD/1M tokens，schema 字段带下划线）
type opencodeCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

// toOpenCodeCost 服务端基础档单价 → OpenCode cost；未计价返回 nil 让字段整体省略，
// 写零会把未计价模型显现成“真的免费”。
func toOpenCodeCost(c *api.ClientModelCost) *opencodeCost {
	if c == nil {
		return nil
	}
	return &opencodeCost{
		Input:      c.Input,
		Output:     c.Output,
		CacheRead:  c.CacheRead,
		CacheWrite: c.CacheWrite,
	}
}

type modalitiesSpec struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

type limitSpec struct {
	Context int `json:"context"`
	Output  int `json:"output"`
}

func defaultCapabilities() []string { return []string{enum.InputModalityText} }

// migrateLegacyProvider 把品牌升级前的 provider 配置迁移到新键：
// 新键不存在时整体搬移；两侧都存在时把旧键里用户自加的模型并入新键，然后删除旧键。
func migrateLegacyProvider(providers map[string]any) {
	legacy, ok := providers[clientModelLegacyProviderID].(map[string]any)
	if !ok {
		return
	}
	current, exists := providers[clientModelProviderID].(map[string]any)
	if !exists {
		providers[clientModelProviderID] = legacy
	} else {
		mergeProviderModels(current, legacy)
	}
	delete(providers, clientModelLegacyProviderID)
}

// mergeProviderModels 把旧 provider 的 models 并入新 provider：
// OpenCode 是 map，Pi 是 []any，两种形态都按「新键优先、旧键只补缺」处理。
func mergeProviderModels(current, legacy map[string]any) {
	switch currentModels := current[clientModelKeyModels].(type) {
	case map[string]any:
		mergeModelMap(currentModels, legacy)
	case []any:
		current[clientModelKeyModels] = mergeModelSlice(currentModels, legacy)
	default:
		if legacyModels, ok := legacy[clientModelKeyModels]; ok {
			current[clientModelKeyModels] = legacyModels
		}
	}
}

// mergeModelMap 把旧 provider 的 map 形态模型按 id 补进新 provider。
func mergeModelMap(currentModels, legacy map[string]any) {
	legacyModels, _ := legacy[clientModelKeyModels].(map[string]any)
	for id, model := range legacyModels {
		if _, exists := currentModels[id]; !exists {
			currentModels[id] = model
		}
	}
}

// mergeModelSlice 把旧 provider 的 []any 形态模型按 id 补进新 provider。
func mergeModelSlice(currentModels []any, legacy map[string]any) []any {
	legacyModels, _ := legacy[clientModelKeyModels].([]any)
	seen := make(map[string]struct{}, len(currentModels))
	for _, model := range currentModels {
		if id, ok := modelID(model); ok {
			seen[id] = struct{}{}
		}
	}
	for _, model := range legacyModels {
		if id, ok := modelID(model); ok {
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
		}
		currentModels = append(currentModels, model)
	}
	return currentModels
}

// modelID 读取模型条目的 id 字段；非对象或缺失 id 时返回 false（按新条目追加）。
func modelID(model any) (string, bool) {
	obj, ok := model.(map[string]any)
	if !ok {
		return "", false
	}
	id, ok := obj[clientModelKeyID].(string)
	return id, ok
}

// OpenCodeTarget 写入 ~/.config/opencode/opencode.json
type OpenCodeTarget struct{}

func (OpenCodeTarget) Key() string   { return clientModelTargetOpenCode }
func (OpenCodeTarget) Label() string { return clientModelLabelOpenCode }
func (OpenCodeTarget) ConfigPaths(home string) []string {
	return []string{filepath.Join(home, clientModelOpenCodePath)}
}

// Write merge 本工具 provider 的 models 到既有配置；provider 段只覆盖本工具管理的键
func (OpenCodeTarget) Write(path, host, apiKey string, models []api.ClientModel) error {
	cfg, err := readJSONObject(path)
	if err != nil {
		return err
	}
	providers := childMap(cfg, clientModelKeyProvider)
	migrateLegacyProvider(providers)
	provider, _ := providers[clientModelProviderID].(map[string]any)
	if provider == nil {
		provider = map[string]any{
			clientModelKeyName: clientModelProviderID,
			clientModelKeyNPM:  clientModelOpenCodeNPM,
		}
		providers[clientModelProviderID] = provider
	}
	// name/baseURL/apiKey 由本工具管理，每次导出覆盖：保留旧值会让存量配置永远停在错误地址。
	// models 保持 merge 语义，保留用户手工添加的模型。
	provider[clientModelKeyName] = clientModelProviderID
	options := childMap(provider, clientModelKeyOptions)
	childMap(options, clientModelKeyHeaders)[constant.HTTPHeaderAuthorization] = clientModelAuthBearer + apiKey
	options[clientModelKeyBaseURL] = host + constant.OpenAIProxyPrefix

	entries := childMap(provider, clientModelKeyModels)
	for _, m := range models {
		caps := m.Capabilities
		if len(caps) == 0 {
			caps = defaultCapabilities()
		}
		entry := opencodeModel{
			Name:       upperFirst(m.Alias),
			Modalities: &modalitiesSpec{Input: caps, Output: []string{enum.InputModalityText}},
			Reasoning:  len(m.ReasoningEfforts) > 0,
			Variants:   toOpenCodeVariants(m.ReasoningEfforts),
			Cost:       toOpenCodeCost(m.Cost),
			Limit: limitSpec{
				Context: positiveOr(m.ContextLength, clientModelDefaultContext),
				Output:  positiveOr(m.MaxOutputTokens, clientModelOpenCodeDefaultOutput),
			},
			Temperature: true,
			ToolCall:    true,
		}
		entry.Attachment = slices.ContainsFunc(caps, func(c string) bool {
			return slices.Contains(constant.ClientModelAttachmentModalities, c)
		})
		entries[m.Alias] = entry
	}

	data, err := sonicMarshal(cfg)
	if err != nil {
		return err
	}
	if err := backupAndWrite(path, data); err != nil {
		return err
	}
	return secureDefaultDir(path)
}

// ─── Pi ───

// piModel Pi models.json 单模型配置
type piModel struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Reasoning     bool     `json:"reasoning"`
	Input         []string `json:"input"`
	ContextWindow int      `json:"contextWindow"`
	MaxTokens     int      `json:"maxTokens"`
	Cost          piCost   `json:"cost"`
	// ThinkingLevelMap 思考级别 → 上游 reasoning_effort（null 隐藏该级别）；未配置档位时省略，沿用 Pi 默认
	ThinkingLevelMap map[string]*string `json:"thinkingLevelMap,omitempty"`
}

type piCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// PiTarget 写入 ~/.pi/agent/models.json
type PiTarget struct{}

func (PiTarget) Key() string   { return clientModelTargetPi }
func (PiTarget) Label() string { return clientModelLabelPi }
func (PiTarget) ConfigPaths(home string) []string {
	return []string{filepath.Join(home, clientModelPiPath)}
}

// Write merge 模型到 providers.<providerID>.models 列表（Pi models.json 顶层为 providers 包裹）
func (PiTarget) Write(path, host, apiKey string, models []api.ClientModel) error {
	cfg, err := readJSONObject(path)
	if err != nil {
		return err
	}
	providers := childMap(cfg, clientModelKeyProviders)
	migrateLegacyProvider(providers)
	provider := childMap(providers, clientModelProviderID)
	// name/baseUrl/apiKey 由本工具管理，每次导出覆盖：保留旧值会让存量配置永远停在错误地址。
	// models 保持 merge 语义：服务端列表内的同名条目整体刷新（否则调价后仍是旧价），
	// 用户自己添加的模型（不在服务端列表内）原样保留。
	provider[clientModelKeyName] = clientModelProviderID
	provider[clientModelKeyBaseUrl] = host + constant.OpenAIProxyPrefix
	provider[clientModelKeyAPIKey] = apiKey
	provider[clientModelKeyAPI] = clientModelAPIOpenAI
	rawModels, _ := provider[clientModelKeyModels].([]any)
	// 服务端列表内的同名条目原地刷新（否则调价后重导出仍是旧价），其余条目（用户自加）不动。
	index := make(map[string]int, len(rawModels))
	for i, rm := range rawModels {
		obj, ok := rm.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := obj[clientModelKeyID].(string); ok {
			index[id] = i
		}
	}
	for _, m := range models {
		entry := newPiModel(m)
		if i, ok := index[m.Alias]; ok {
			rawModels[i] = entry
			continue
		}
		rawModels = append(rawModels, entry)
	}
	provider[clientModelKeyModels] = rawModels

	data, err := sonicMarshal(cfg)
	if err != nil {
		return err
	}
	if err := backupAndWrite(path, data); err != nil {
		return err
	}
	return secureDefaultDir(path)
}

// newPiModel 生成 Pi 单模型配置：Pi 的 input 只接受 text/image（pdf/video/audio
// 写入会让 Pi 拒绝加载整份配置），长度缺失时回落默认值。
// Pi 要求每个模型都带 cost 元数据，未计价（nil）时回落零值。
func newPiModel(m api.ClientModel) piModel {
	cost := m.Cost
	if cost == nil {
		cost = &api.ClientModelCost{}
	}
	return piModel{
		ThinkingLevelMap: toPiThinkingLevelMap(m.ReasoningEfforts),
		ID:               m.Alias,
		Name:             m.Alias,
		Reasoning:        true,
		Input:            piInputModalities(m.Capabilities),
		ContextWindow:    positiveOr(m.ContextLength, clientModelDefaultContext),
		MaxTokens:        positiveOr(m.MaxOutputTokens, clientModelPiDefaultMaxTokens),
		Cost: piCost{
			Input:      cost.Input,
			Output:     cost.Output,
			CacheRead:  cost.CacheRead,
			CacheWrite: cost.CacheWrite,
		},
	}
}

// piInputModalities Pi / DSH 的 input 只接受 text/image：其余模态写入会让目标拒绝加载整份配置，
// 过滤后为空时回落 text。
func piInputModalities(capabilities []string) []string {
	modalities := lo.Filter(capabilities, func(capability string, _ int) bool {
		return slices.Contains(constant.ClientModelPiInputModalities, capability)
	})
	if len(modalities) == 0 {
		return defaultCapabilities()
	}
	return modalities
}

// toPiThinkingLevelMap 推理强度档位 → Pi thinkingLevelMap：支持的档位同名透传、其余置 null 隐藏；
// off 仅在模型支持 none 时映射为 none，否则省略（沿用 Pi 默认：不传推理参数）。未配置返回 nil。
func toPiThinkingLevelMap(efforts []string) map[string]*string {
	if len(efforts) == 0 {
		return nil
	}
	levels := make(map[string]*string, len(enum.ReasoningEfforts))
	for _, e := range enum.ReasoningEfforts {
		value := lo.ToPtr(e)
		if !slices.Contains(efforts, e) {
			value = nil
		}
		if e == enum.ReasoningEffortNone {
			if value != nil {
				levels[clientModelThinkingLevelOff] = value
			}
			continue
		}
		levels[e] = value
	}
	return levels
}

// ─── 共享工具 ───

// upperFirst 首字符大写、其余原样；空串与多字节首字符都安全
func upperFirst(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(first)) + s[size:]
}

// secureDefaultDir 默认安装路径位于 ~/.pi 或 ~/.config 下时收紧目录权限到 0700
func secureDefaultDir(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return ierr.Wrap(ierr.ErrInternal, err, "resolve home directory")
	}
	dir := filepath.Dir(path)
	if withinHome(dir, home) && dir != home {
		if chmodErr := os.Chmod(dir, 0o700); chmodErr != nil { //nolint:gosec // directory needs 0700 for execute
			return ierr.Wrap(ierr.ErrInternal, chmodErr, "secure config directory")
		}
	}
	return nil
}

// withinHome 判断 path 是否位于 home 内
func withinHome(path, home string) bool {
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return false
	}
	return rel != clientModelParentRel && !strings.HasPrefix(rel, clientModelParentRelSep)
}
