package model

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// MiniMaxCodeTarget 将所选模型合并到 MiniMax Code 的 BYOK 供应商，不切换默认模型。
type MiniMaxCodeTarget struct{}

func (MiniMaxCodeTarget) Key() string   { return clientModelTargetMiniMaxCode }
func (MiniMaxCodeTarget) Label() string { return clientModelLabelMiniMaxCode }
func (MiniMaxCodeTarget) ConfigPaths(home string) []string {
	dir := cmp.Or(
		strings.TrimSpace(os.Getenv(clientModelMiniMaxDataEnv)),
		strings.TrimSpace(os.Getenv(clientModelMavisDataEnv)),
		filepath.Join(home, clientModelMiniMaxDir),
	)
	return []string{filepath.Join(dir, clientModelMiniMaxConfig)}
}

type miniMaxConfig struct {
	Providers map[string]miniMaxProvider `yaml:"custom_provider"`
}

type miniMaxProvider struct {
	Name    string
	Kind    string
	Enabled bool
	API     string
	Options struct {
		BaseURL string `yaml:"baseURL"`
		APIKey  string `yaml:"apiKey"`
	}
	Models map[string]miniMaxModel
}

type miniMaxModel struct {
	// 识别模型级手写协议或地址，不将它们误当作可覆盖的供应商默认值。
	Overrides  map[string]any `yaml:",inline"`
	Name       string
	Enabled    bool
	Limit      limitSpec
	Modalities modalitiesSpec
	Attachment bool
	Source     string `yaml:"configuration_source"`
	Reasoning  bool   `yaml:"reasoning,omitempty"`
	Thinking   struct {
		EffortOptions []string `yaml:"effortOptions"`
	} `yaml:"thinking,omitempty"`
}

func (MiniMaxCodeTarget) Write(path, host, apiKey string, models []api.ClientModel) error {
	return writeDefault(MiniMaxCodeTarget{}, path, host, apiKey, models)
}

func (b *batch) prepareMiniMaxCode() error {
	path, apiKey, models := b.conn.Path, b.apiKey, b.models
	root, err := readMiniMaxConfig(path)
	if err != nil {
		return err
	}
	var cfg miniMaxConfig
	if err := root.Decode(&cfg); err != nil {
		return ierr.New(ierr.ErrValidation, i18n.Text(invalidMiniMaxProviderEN, invalidMiniMaxProviderZH))
	}
	baseURL := b.conn.baseURL(b.protocol)
	id := b.conn.ID
	previous := cfg.Providers[id]
	provider := miniMaxProvider{
		Name:    cmp.Or(previous.Name, clientModelLabelArisMass),
		Kind:    clientModelMiniMaxCustomKind,
		Enabled: true,
		API:     b.protocol,
		Models:  make(map[string]miniMaxModel, len(models)),
	}
	provider.Options.BaseURL = baseURL
	provider.Options.APIKey = apiKey
	for _, m := range models {
		provider.Models[m.Alias] = newMiniMaxModel(m, previous.Models[m.Alias].Name)
	}
	var patch yaml.Node
	if err := patch.Encode(miniMaxConfig{Providers: map[string]miniMaxProvider{id: provider}}); err != nil {
		return ierr.New(ierr.ErrInternal, i18n.Text(encodeMiniMaxProviderEN, encodeMiniMaxProviderZH))
	}
	if err := mergeMiniMaxFields(root, &patch); err != nil {
		return err
	}
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(len(clientModelYAMLIndent))
	if err := encoder.Encode(root); err != nil {
		return ierr.New(ierr.ErrInternal, i18n.Text(encodeMiniMaxConfigEN, encodeMiniMaxConfigZH))
	}
	if err := encoder.Close(); err != nil {
		return ierr.New(ierr.ErrInternal, i18n.Text(closeMiniMaxEncoderEN, closeMiniMaxEncoderZH))
	}
	return b.add(buf.Bytes())
}

func readMiniMaxConfig(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(readMiniMaxConfigEN, readMiniMaxConfigZH))
	}
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	err = decoder.Decode(&doc)
	if errors.Is(err, io.EOF) {
		return &yaml.Node{Kind: yaml.MappingNode}, nil
	}
	if err != nil || !errors.Is(decoder.Decode(&yaml.Node{}), io.EOF) {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(singleMiniMaxDocumentEN, singleMiniMaxDocumentZH))
	}
	return doc.Content[firstIndex], nil
}

func newMiniMaxModel(m api.ClientModel, name string) miniMaxModel {
	caps := m.Capabilities
	if len(caps) == emptyLength {
		caps = defaultCapabilities()
	}
	entry := miniMaxModel{
		Name:    cmp.Or(name, m.Alias),
		Enabled: true,
		Limit: limitSpec{
			Context: positiveOr(m.ContextLength, constant.DefaultModelContextLength),
			Output:  positiveOr(m.MaxOutputTokens, constant.DefaultModelMaxOutputTokens),
		},
		Modalities: modalitiesSpec{Input: caps, Output: defaultCapabilities()},
		Attachment: slices.ContainsFunc(caps, func(c string) bool { return c != enum.InputModalityText }),
		Source:     clientModelMiniMaxManual,
		Reasoning:  len(m.ReasoningEfforts) > emptyLength,
	}
	entry.Thinking.EffortOptions = m.ReasoningEfforts
	return entry
}

// 只覆盖补丁中出现的叶子，保留其他设置、模型、字段顺序和注释。
func mergeMiniMaxFields(dst, patch *yaml.Node) error {
	if dst.Kind != yaml.MappingNode {
		return ierr.New(ierr.ErrValidation, i18n.Text(miniMaxMappingEN, miniMaxMappingZH))
	}
	fields := make(map[string]*yaml.Node, len(dst.Content)/yamlPairSize)
	for i := firstIndex; i < len(dst.Content); i += yamlPairSize {
		key := dst.Content[i]
		// 别名键的 Value 是锚点名，不是解码后的键，可能把补丁写到另一个供应商。
		if key.Kind != yaml.ScalarNode {
			return ierr.New(ierr.ErrValidation, i18n.Text(miniMaxScalarKeysEN, miniMaxScalarKeysZH))
		}
		if key.ShortTag() == clientModelYAMLMergeTag {
			return ierr.New(ierr.ErrValidation, i18n.Text(miniMaxInheritedEN, miniMaxInheritedZH))
		}
		fields[key.Value] = dst.Content[i+yamlValueOffset]
	}
	for i := firstIndex; i < len(patch.Content); i += yamlPairSize {
		key, value := patch.Content[i], patch.Content[i+yamlValueOffset]
		current := fields[key.Value]
		if current == nil {
			dst.Content = append(dst.Content, key, value)
			continue
		}
		// 修改被其他配置引用的锚点会把新凭据同步到无关供应商。
		if current.Anchor != emptyText || current.Kind == yaml.AliasNode {
			return ierr.New(ierr.ErrValidation, i18n.Text(miniMaxSharedEN, miniMaxSharedZH))
		}
		if value.Kind == yaml.MappingNode {
			if err := mergeMiniMaxFields(current, value); err != nil {
				return err
			}
			continue
		}
		if slices.ContainsFunc(current.Content, hasYAMLAnchor) {
			return ierr.New(ierr.ErrValidation, i18n.Text(miniMaxAnchoredEN, miniMaxAnchoredZH))
		}
		value.HeadComment = current.HeadComment
		value.LineComment = current.LineComment
		value.FootComment = current.FootComment
		*current = *value
	}
	return nil
}

// 整个列表替换时，元素上的锚点也可能被未选中的模型引用。
func hasYAMLAnchor(node *yaml.Node) bool {
	return node.Anchor != emptyText || slices.ContainsFunc(node.Content, hasYAMLAnchor)
}
