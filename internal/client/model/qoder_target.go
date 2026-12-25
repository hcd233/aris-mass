package model

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// clientModelQoderEffortLevels Qoder 思考能力支持显式 effort 的推理档位
var clientModelQoderEffortLevels = []string{
	enum.ReasoningEffortLow, enum.ReasoningEffortMedium, enum.ReasoningEffortHigh,
	enum.ReasoningEffortXHigh, enum.ReasoningEffortMax,
}

// qoderModel Qoder settings.json providers.<id>.models 单模型配置
type qoderModel struct {
	Model           string            `json:"model"`
	DisplayName     string            `json:"displayName"`
	ContextWindow   int               `json:"contextWindow"`
	MaxOutputTokens int               `json:"maxOutputTokens"`
	Capabilities    qoderCapabilities `json:"capabilities"`
}

// qoderCapabilities Qoder 模型能力块
type qoderCapabilities struct {
	Vision   bool           `json:"vision"`
	Thinking *qoderThinking `json:"thinking,omitempty"`
}

// qoderThinking Qoder 模型思考能力
type qoderThinking struct {
	Modes                 []string `json:"modes"`
	SupportsEffort        bool     `json:"supportsEffort"`
	SupportedEffortLevels []string `json:"supportedEffortLevels"`
}

// QoderTarget 写入 Qoder 桌面端 settings.json 的 providers 块
type QoderTarget struct{}

func (QoderTarget) Key() string   { return clientModelTargetQoder }
func (QoderTarget) Label() string { return clientModelLabelQoder }

// ConfigPaths 返回已存在的 Qoder settings：国际版（~/.qoder）与国内版（~/.qoder-cn）。
// 两个客户端都初始化过时两个都写，避免只配置了用户没在用的那个；
// 都不存在时回落国内版路径，由 Write 提示先启动一次 Qoder。
func (QoderTarget) ConfigPaths(home string) []string {
	domestic := filepath.Join(home, clientModelQoderCNPath)
	existing := lo.Filter([]string{
		filepath.Join(home, clientModelQoderPath),
		domestic,
	}, func(path string, _ int) bool {
		_, err := os.Stat(path)
		return err == nil
	})
	if len(existing) == emptyLength {
		return []string{domestic}
	}
	return existing
}

// Write 幂等 patch providers：按 baseUrl 匹配已指向本网关的 provider 原地刷新，
// 未命中时新建 qoder-custom-<uuid>；其余配置与用户自加模型原样保留。
func (QoderTarget) Write(path, host, apiKey string, models []api.ClientModel) error {
	return writeDefault(QoderTarget{}, path, host, apiKey, models)
}

func (b *batch) prepareQoder() error {
	path, apiKey, models := b.conn.Path, b.apiKey, b.models
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return ierr.New(ierr.ErrValidation, i18n.Text(qoderSettingsMissingEN, qoderSettingsMissingZH))
		}
		return ierr.Wrap(ierr.ErrInternal, err, i18n.Text(statQoderSettingsEN, statQoderSettingsZH))
	}
	cfg, err := readJSONObject(path)
	if err != nil {
		return err
	}
	providers := childMap(cfg, clientModelKeyProviders)
	provider := childMap(providers, b.conn.ID)
	provider[clientModelKeyBaseUrl] = b.conn.baseURL(b.protocol)
	provider[clientModelKeyAPIKey] = apiKey
	provider[clientModelKeyType] = clientModelQoderProviderType
	provider[clientModelKeyProtocol] = b.conn.adapter(b.protocol)
	provider[clientModelKeyAuthType] = clientModelQoderAuthType
	if b.protocol == apiMessages {
		provider[clientModelKeyAuthType] = qoderAPIKey
	}

	rawModels, _ := provider[clientModelKeyModels].([]any)
	index := make(map[string]int, len(rawModels))
	for i, raw := range rawModels {
		obj, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := obj[clientModelKeyModel].(string); ok {
			index[name] = i
		}
	}
	// 服务端列表内的同名条目整体刷新，用户自加模型原样保留
	for _, m := range models {
		entry := newQoderModel(m)
		if i, ok := index[m.Alias]; ok {
			rawModels[i] = entry
			continue
		}
		rawModels = append(rawModels, entry)
	}
	provider[clientModelKeyModels] = rawModels
	provider[clientModelKeyModel] = qoderDefaultModel(provider, rawModels, models)

	data, err := sonicMarshal(cfg)
	if err != nil {
		return err
	}
	return b.add(data)
}

// newQoderModel 服务端模型 → Qoder 模型条目：长度缺失回落默认值，思考能力只保留 Qoder 支持的档位。
func newQoderModel(m api.ClientModel) qoderModel {
	return qoderModel{
		Model:           m.Alias,
		DisplayName:     m.Alias,
		ContextWindow:   positiveOr(m.ContextLength, clientModelDefaultContext),
		MaxOutputTokens: positiveOr(m.MaxOutputTokens, clientModelQoderDefaultOutput),
		Capabilities: qoderCapabilities{
			Vision:   slices.Contains(m.Capabilities, enum.InputModalityImage),
			Thinking: toQoderThinking(m.ReasoningEfforts),
		},
	}
}

// toQoderThinking 推理档位 → Qoder thinking：仅保留 low/medium/high/xhigh/max，
// 过滤后为空（未配置或只支持 none/minimal）时整体省略，避免声明模型不具备的能力。
func toQoderThinking(efforts []string) *qoderThinking {
	levels := lo.Filter(efforts, func(effort string, _ int) bool {
		return slices.Contains(clientModelQoderEffortLevels, effort)
	})
	if len(levels) == emptyLength {
		return nil
	}
	return &qoderThinking{
		Modes:                 []string{clientModelQoderThinkingMode},
		SupportsEffort:        true,
		SupportedEffortLevels: levels,
	}
}

// qoderDefaultModel 顶层默认模型：既有值仍在最终列表内则保留，否则回落第一个选中别名。
func qoderDefaultModel(provider map[string]any, rawModels []any, models []api.ClientModel) string {
	existing, _ := provider[clientModelKeyModel].(string)
	stillPresent := slices.ContainsFunc(rawModels, func(raw any) bool {
		obj, ok := raw.(map[string]any)
		return ok && obj[clientModelKeyModel] == existing
	})
	if existing != emptyText && stillPresent {
		return existing
	}
	if len(models) > emptyLength {
		return models[firstIndex].Alias
	}
	return existing
}
