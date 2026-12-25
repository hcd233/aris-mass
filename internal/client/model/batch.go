package model

import (
	"slices"
	"strings"

	"github.com/hcd233/aris-mass/internal/client/api"
	"github.com/hcd233/aris-mass/internal/client/i18n"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// ExportPlan 在确认完成后才接收密钥；空协议表示每条连接各自沿用。
type ExportPlan struct {
	Connections []Connection
	Models      []api.ClientModel
	Protocol    string
}

type pendingFile struct {
	path       string
	before     fileStamp
	data       []byte
	privateDir bool
}

type batch struct {
	conn     Connection
	protocol string
	apiKey   string
	models   []api.ClientModel
	files    []pendingFile
}

func (b *batch) add(data []byte) error {
	key := b.conn.key
	b.files = append(b.files, pendingFile{path: b.conn.Path, before: b.conn.config, data: data, privateDir: key == clientModelTargetPi || key == clientModelTargetOpenCode})
	return nil
}

func writeDefault(target Target, path, host, apiKey string, models []api.ClientModel) error {
	choices, err := inspectPath(target.Key(), path, host)
	if err != nil {
		return err
	}
	if target.Key() == clientModelTargetMiniMaxCode {
		choices = slices.DeleteFunc(choices, func(c Connection) bool { return c.requiresChoice })
	}
	if len(choices) != singleChoice {
		return ierr.New(ierr.ErrValidation, i18n.Text(chooseProviderEN, chooseProviderZH))
	}
	plan := ExportPlan{Connections: choices, Models: models}
	_, err = plan.Apply(apiKey)
	return err
}

func (plan ExportPlan) Apply(apiKey string) ([]string, error) {
	if len(plan.Connections) == emptyLength {
		return nil, ierr.New(ierr.ErrValidation, i18n.Text(missingExportConnectionEN, missingExportConnectionZH))
	}
	b := batch{models: plan.Models, apiKey: apiKey}
	backups := []string{}
	paths := map[string]bool{}
	for _, c := range plan.Connections {
		if paths[c.Path] {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(oneProviderPerFileEN, oneProviderPerFileZH))
		}
		paths[c.Path] = true
		b.conn = c
		b.protocol = c.Changes(plan.Models, plan.Protocol).Protocol
		if !slices.Contains(c.protocols(), b.protocol) {
			return nil, ierr.New(ierr.ErrValidation, i18n.Text(unsupportedProtocolEN, unsupportedProtocolZH))
		}
		if err := b.prepare(); err != nil {
			return nil, err
		}
	}
	for _, file := range b.files {
		if file.before.exists {
			backups = append(backups, file.path+backupSuffix)
		}
	}
	if err := commitFiles(b.files); err != nil {
		return nil, err
	}
	return backups, nil
}

func (b *batch) prepare() error {
	switch b.conn.key {
	case clientModelTargetOpenCode:
		return b.prepareOpenCode()
	case clientModelTargetPi:
		return b.preparePi()
	case clientModelTargetMiniMaxCode:
		return b.prepareMiniMaxCode()
	case clientModelTargetQoder:
		return b.prepareQoder()
	case clientModelTargetDSH:
		return b.prepareDSH()
	case clientModelTargetCodex:
		return b.prepareCodex()
	case clientModelTargetClaudeCode:
		return b.prepareClaudeCode()
	default:
		return ierr.New(ierr.ErrValidation, i18n.Text(unknownTargetEN, unknownTargetZH))
	}
}

func (b *batch) configureOpenCode(provider map[string]any) {
	provider[clientModelKeyName] = clientModelProviderID
	optionKey, packageKey := clientModelKeyOptions, clientModelKeyNPM
	if b.conn.isModern {
		optionKey, packageKey = openCodeSettings, openCodePackage
	}
	provider[packageKey] = b.conn.adapter(b.protocol)
	options := childMap(provider, optionKey)
	options[clientModelKeyBaseURL] = b.conn.baseURL(b.protocol)
	owner := options
	if b.conn.isModern {
		owner = provider
	}
	headers := childMap(owner, clientModelKeyHeaders)
	for k := range headers {
		if strings.EqualFold(k, constant.HTTPHeaderAuthorization) || strings.EqualFold(k, headerAPIKey) {
			delete(headers, k)
		}
	}
	if b.conn.isModern || b.protocol != clientModelAPIOpenAI {
		options[clientModelKeyAPIKey] = b.apiKey
		if len(headers) == emptyLength {
			delete(owner, clientModelKeyHeaders)
		}
	} else {
		delete(options, clientModelKeyAPIKey)
		headers[constant.HTTPHeaderAuthorization] = clientModelAuthBearer + b.apiKey
	}
}

// 新版 OpenCode 的模型字段与旧版不同，不能把 modalities、tool_call 等写到顶层。
func modernModel(entry opencodeModel, m api.ClientModel) map[string]any {
	caps := map[string]any{keyTools: true, keyTemperature: true, clientModelKeyInput: entry.Modalities.Input, keyOutput: entry.Modalities.Output}
	if entry.Reasoning {
		caps[keyReasoning] = map[string]any{keySupported: true, keyEffort: m.ReasoningEfforts}
	}
	out := map[string]any{clientModelKeyName: entry.Name, keyLimit: entry.Limit, keyCapabilities: caps}
	if cost := m.Cost; cost != nil {
		out[keyCost] = map[string]any{clientModelKeyInput: cost.Input, keyOutput: cost.Output, keyCache: map[string]float64{keyRead: cost.CacheRead, keyWrite: cost.CacheWrite}}
	}
	return out
}
