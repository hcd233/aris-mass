package model

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Connection 只携带预览所需信息和文件指纹，不把凭据带进终端模型。
type Connection struct {
	requiresChoice bool
	Path           string
	ID             string
	Current        string
	key            string
	host           string
	models         []string
	isModern       bool
	config         fileStamp
	credentials    fileStamp
}

type fileStamp struct {
	exists    bool
	sum       [sha256.Size]byte
	hadBackup bool
	backupSum [sha256.Size]byte
}

func readSnapshot(path string) ([]byte, fileStamp, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fileStamp{}, nil
	}
	if err != nil {
		return nil, fileStamp{}, ierr.Wrap(ierr.ErrInternal, err, i18n.Text(readExportFileEN, readExportFileZH))
	}
	stamp := fileStamp{exists: true, sum: sha256.Sum256(data)}
	backup := path + backupSuffix
	stamp.hadBackup, err = backupExists(backup)
	if err != nil {
		return nil, fileStamp{}, err
	}
	if stamp.hadBackup {
		previous, readErr := os.ReadFile(filepath.Clean(backup))
		if readErr != nil {
			return nil, fileStamp{}, ierr.Wrap(ierr.ErrInternal, readErr, i18n.Text(readPreviousBackupEN, readPreviousBackupZH))
		}
		stamp.backupSum = sha256.Sum256(previous)
	}
	return data, stamp, nil
}

// Change 区分跟随连接切换的模型和 DSH 会删除的模型。
type Change struct {
	Protocol string
	Affected []string
	Removed  []string
	switched bool
}

func (ch Change) NeedsReview() bool { return ch.switched || len(ch.Removed) > emptyLength }

func (c Connection) Changes(selected []api.ClientModel, requested string) Change {
	protocol := cmp.Or(requested, c.Current, clientModelAPIOpenAI)
	ch := Change{Protocol: protocol, switched: c.Current != unsetProtocol && protocol != c.Current}
	chosen := lo.KeyBy(selected, func(m api.ClientModel) string { return m.Alias })
	for _, id := range c.models {
		if _, ok := chosen[id]; ok {
			continue
		}
		switch {
		case c.key == clientModelTargetDSH:
			ch.Removed = append(ch.Removed, id)
		case ch.switched:
			ch.Affected = append(ch.Affected, id)
		}
	}
	return ch
}

func (c Connection) protocols() []string {
	switch c.key {
	case clientModelTargetClaudeCode:
		return []string{apiMessages}
	case clientModelTargetCodex:
		return []string{apiResponses}
	}
	return []string{clientModelAPIOpenAI, apiResponses, apiMessages}
}

func (c Connection) baseURL(protocol string) string {
	if protocol != apiMessages {
		return c.host + constant.OpenAIProxyPrefix
	}
	if c.key == clientModelTargetOpenCode {
		return c.host + constant.AnthropicProxyPrefix
	}
	return c.host + constant.AnthropicProxyZonePrefix
}

// InspectTarget 单一路径可有多个候选，须在交互中按文件明确选择，不能依赖 map 顺序。
func InspectTarget(target Target, home, host string) ([]Connection, error) {
	result := []Connection{}
	for _, path := range target.ConfigPaths(home) {
		choices, err := inspectPath(target.Key(), path, host)
		if err != nil {
			return nil, err
		}
		result = append(result, choices...)
	}
	return result, nil
}

func inspectPath(key, path, host string) ([]Connection, error) {
	data, stamp, err := readSnapshot(path)
	if err != nil {
		return nil, err
	}
	c := Connection{
		Path:   path,
		ID:     clientModelProviderID,
		key:    key,
		host:   strings.TrimRight(host, urlPathSeparator),
		config: stamp,
	}
	switch key {
	case clientModelTargetCodex, clientModelTargetClaudeCode:
		c.Current = c.protocols()[firstIndex]
		return []Connection{c}, nil
	case clientModelTargetDSH:
		if _, err := os.Stat(filepath.Dir(path)); err != nil {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(dshProfileMissingEN, dshProfileMissingZH))
		}
		c.ID = clientModelDSHProviderID
		_, c.credentials, err = readSnapshot(dshCredentialsPath(path))
		if err != nil {
			return nil, err
		}
		entry, _, err := parseDSHEntry(string(data))
		if err != nil {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidDSHPatchEN, invalidDSHPatchZH))
		}
		return c.identify(entry.Config)
	case clientModelTargetMiniMaxCode:
		root, err := readMiniMaxConfig(path)
		if err != nil {
			return nil, err
		}
		var cfg miniMaxConfig
		if err := root.Decode(&cfg); err != nil {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidMiniMaxProviderEN, invalidMiniMaxProviderZH))
		}
		return c.miniMaxConnections(cfg.Providers)
	case clientModelTargetQoder:
		if !stamp.exists {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(qoderSettingsMissingEN, qoderSettingsMissingZH))
		}
	}
	cfg := map[string]any{}
	if len(data) > emptyLength && sonicUnmarshal(data, &cfg) != nil {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidJSONEN, invalidJSONZH))
	}
	return c.identify(cfg)
}

func (c Connection) identify(cfg map[string]any) ([]Connection, error) {
	key := clientModelKeyProviders
	if c.key == clientModelTargetOpenCode {
		_, modern := cfg[clientModelKeyProviders]
		_, legacy := cfg[clientModelKeyProvider]
		if modern && legacy {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(conflictingOpenCodeFormatsEN, conflictingOpenCodeFormatsZH))
		}
		c.isModern = modern
		if !modern {
			key = clientModelKeyProvider
		}
	}
	providers, ok := cfg[key].(map[string]any)
	if !ok && cfg[key] != nil {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidProvidersEN, invalidProvidersZH))
	}
	if c.key == clientModelTargetQoder {
		return c.qoderConnections(providers)
	}
	if c.key != clientModelTargetDSH {
		if err := checkLegacy(providers, c); err != nil {
			return nil, err
		}
		migrateLegacyProvider(providers)
	}
	value, found := providers[c.ID]
	if !found {
		return []Connection{c}, nil
	}
	provider, ok := value.(map[string]any)
	if !ok {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidProviderEN, invalidProviderZH))
	}
	protocol, err := c.providerProtocol(provider)
	if err != nil {
		return nil, err
	}
	c.Current = protocol
	if err := c.collectModels(provider[clientModelKeyModels]); err != nil {
		return nil, err
	}
	return []Connection{c}, nil
}

func checkLegacy(providers map[string]any, c Connection) error {
	old, exists := providers[clientModelLegacyProviderID]
	if !exists {
		return nil
	}
	legacy, ok := old.(map[string]any)
	if !ok {
		return ierr.New(ierr.ErrValidation, i18n.Text(invalidLegacyProviderEN, invalidLegacyProviderZH))
	}
	if current, ok := providers[c.ID].(map[string]any); ok {
		before, err := c.providerProtocol(legacy)
		after, currentErr := c.providerProtocol(current)
		if err != nil || currentErr != nil || before != after {
			return ierr.New(ierr.ErrValidation, i18n.Text(conflictingLegacyProtocolsEN, conflictingLegacyProtocolsZH))
		}
	}
	return c.collectModels(legacy[clientModelKeyModels])
}

func (c Connection) providerProtocol(p map[string]any) (string, error) {
	field := clientModelKeyAPI
	if c.key == clientModelTargetQoder {
		field = clientModelKeyProtocol
	}
	if c.key == clientModelTargetOpenCode {
		field = clientModelKeyNPM
		wrongAdapter, wrongOptions := openCodePackage, openCodeSettings
		if c.isModern {
			field, wrongAdapter = wrongAdapter, field
			wrongOptions = clientModelKeyOptions
		}
		_, mixedAdapter := p[wrongAdapter]
		_, mixedOptions := p[wrongOptions]
		if mixedAdapter || mixedOptions {
			return unsetProtocol, ierr.New(ierr.ErrValidation, i18n.Text(mixedAdaptersEN, mixedAdaptersZH))
		}
	}
	raw, present := p[field]
	if !present {
		return clientModelAPIOpenAI, nil
	}
	for _, protocol := range c.protocols() {
		if raw == c.adapter(protocol) {
			return protocol, nil
		}
	}
	return unsetProtocol, ierr.New(ierr.ErrValidation, i18n.Text(unknownProtocolEN, unknownProtocolZH))
}

func (c Connection) adapter(protocol string) string {
	if c.key == clientModelTargetQoder {
		switch protocol {
		case apiMessages:
			return qoderAnthropic
		case apiResponses:
			return apiResponses
		default:
			return clientModelQoderProtocol
		}
	}
	if c.key != clientModelTargetOpenCode {
		return protocol
	}
	if c.isModern {
		switch protocol {
		case apiMessages:
			return modernMessages
		case apiResponses:
			return modernResponses
		default:
			return modernChat
		}
	}
	switch protocol {
	case apiMessages:
		return sdkMessages
	case apiResponses:
		return sdkResponses
	default:
		return clientModelOpenCodeNPM
	}
}

func validateModelEntry(id string, entry any) error {
	m, ok := entry.(map[string]any)
	if !ok || strings.TrimSpace(id) == emptyText {
		return ierr.New(ierr.ErrValidation, i18n.Text(invalidProviderModelEN, invalidProviderModelZH))
	}
	for _, key := range []string{
		clientModelKeyAPI, clientModelKeyBaseUrl, clientModelKeyBaseURL,
		clientModelKeyProvider, openCodePackage, clientModelKeyProtocol,
	} {
		if _, found := m[key]; found {
			return ierr.New(ierr.ErrValidation, i18n.Text(modelOverrideEN, modelOverrideZH))
		}
	}
	return nil
}

func (c *Connection) collectModels(raw any) error {
	if raw == nil {
		return nil
	}
	names := map[string]bool{}
	switch c.key {
	case clientModelTargetOpenCode:
		entries, ok := raw.(map[string]any)
		if !ok {
			return ierr.New(ierr.ErrValidation, i18n.Text(invalidOpenCodeModelsEN, invalidOpenCodeModelsZH))
		}
		for id, m := range entries {
			if err := validateModelEntry(id, m); err != nil {
				return err
			}
			names[id] = true
		}
	default:
		entries, ok := raw.([]any)
		if !ok {
			return ierr.New(ierr.ErrValidation, i18n.Text(invalidProviderModelsEN, invalidProviderModelsZH))
		}
		field := clientModelKeyID
		if c.key == clientModelTargetQoder {
			field = clientModelKeyModel
		}
		for _, entry := range entries {
			m, _ := entry.(map[string]any)
			id, _ := m[field].(string)
			if err := validateModelEntry(id, entry); err != nil {
				return err
			}
			names[id] = true
		}
	}
	c.models = slices.Sorted(maps.Keys(names))
	return nil
}

func (c Connection) miniMaxConnections(providers map[string]miniMaxProvider) ([]Connection, error) {
	choices := []Connection{}
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		p := providers[id]
		base := strings.TrimRight(p.Options.BaseURL, urlPathSeparator)
		if base != c.baseURL(clientModelAPIOpenAI) && base != c.baseURL(apiMessages) {
			continue
		}
		if !slices.Contains(c.protocols(), p.API) || strings.TrimSpace(id) == emptyText || base != c.baseURL(p.API) {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidMiniMaxProtocolEN, invalidMiniMaxProtocolZH))
		}
		match := c
		match.requiresChoice = id != clientModelProviderID && p.API != clientModelAPIOpenAI
		match.ID = id
		match.Current = p.API
		for name, m := range p.Models {
			if err := validateModelEntry(name, m.Overrides); err != nil {
				return nil, err
			}
		}
		match.models = slices.Sorted(maps.Keys(p.Models))
		choices = append(choices, match)
	}
	if len(choices) == emptyLength {
		if _, occupied := providers[c.ID]; occupied {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(miniMaxIDTakenEN, miniMaxIDTakenZH))
		}
		return []Connection{c}, nil
	}
	// 兼顾旧配置中的同址自定义 Chat 连接，其他手写协议必须手动选择。
	return choices, nil
}

func (c Connection) qoderConnections(providers map[string]any) ([]Connection, error) {
	choices := []Connection{}
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		p, _ := providers[id].(map[string]any)
		base, _ := p[clientModelKeyBaseUrl].(string)
		base = strings.TrimRight(base, urlPathSeparator)
		if base != c.baseURL(clientModelAPIOpenAI) && base != c.baseURL(apiMessages) {
			continue
		}
		if !strings.HasPrefix(id, clientModelQoderProviderPrefix) {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(unknownQoderIDEN, unknownQoderIDZH))
		}
		protocol, err := c.providerProtocol(p)
		if err != nil || base != c.baseURL(protocol) {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(invalidQoderProtocolEN, invalidQoderProtocolZH))
		}
		match := c
		match.ID = id
		match.Current = protocol
		if err := match.collectModels(p[clientModelKeyModels]); err != nil {
			return nil, err
		}
		choices = append(choices, match)
	}
	if len(choices) == emptyLength {
		c.ID = clientModelQoderProviderPrefix + uuid.NewString()
		return []Connection{c}, nil
	}
	return choices, nil
}
