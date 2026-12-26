package modelsdev

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Catalog 固定每个精确模型键的来源。单条记录延迟解码，错误不波及其他模型。
type Catalog struct{ entries map[string]catalogEntry }

type catalogEntry struct {
	provider string
	raw      string
}

func parseCatalogProviders(raw []byte) (map[string]ast.Node, error) {
	if !sonic.Valid(raw) {
		return nil, ierr.New(ierr.ErrDTOUnmarshal, "invalid models.dev catalog")
	}
	// 用原文切片建立索引，避免为未查询的全部模型构造解码树。
	root := ast.NewRaw(string(raw))
	it, err := root.Properties()
	if err != nil {
		return nil, ierr.Wrap(ierr.ErrDTOUnmarshal, err, "parse models.dev catalog")
	}
	providers := make(map[string]ast.Node)
	var field ast.Pair
	for it.Next(&field) {
		if field.Value.TypeSafe() != ast.V_OBJECT {
			return nil, ierr.New(ierr.ErrDTOUnmarshal, "invalid models.dev provider")
		}
		if models := field.Value.Get(modelsField); models.Exists() {
			providers[field.Key] = *models
		}
	}
	return providers, nil
}

// ParseCatalog 校验结构后按官方优先、其余渠道名升序建立只读索引。
func ParseCatalog(raw []byte) (*Catalog, error) {
	providers, err := parseCatalogProviders(raw)
	if err != nil {
		return nil, err
	}
	entries := make(map[string]catalogEntry)
	ordered := slices.Concat(constant.ModelsDevOfficialProviders, slices.Sorted(maps.Keys(providers)))
	var v2 bool
	for _, name := range ordered {
		provider, ok := providers[name]
		delete(providers, name)
		if !ok || strings.TrimSpace(name) == "" {
			continue
		}
		models, err := provider.Properties()
		if err != nil {
			return nil, ierr.Wrap(ierr.ErrDTOUnmarshal, err, "parse models.dev models")
		}
		var model ast.Pair
		for models.Next(&model) {
			if strings.TrimSpace(model.Key) == "" {
				continue
			}
			record, err := model.Value.Raw()
			if err != nil {
				return nil, ierr.Wrap(ierr.ErrDTOUnmarshal, err, "parse models.dev model")
			}
			if !v2 {
				v2 = isV2Record(sonic.NoCopyRawMessage(record))
			}
			if _, exists := entries[model.Key]; !exists {
				entries[model.Key] = catalogEntry{provider: name, raw: record}
			}
		}
	}
	if !v2 {
		return nil, ierr.New(ierr.ErrDTOUnmarshal, "empty or incompatible models.dev catalog")
	}
	return &Catalog{entries: entries}, nil
}

func isV2Record(raw sonic.NoCopyRawMessage) bool {
	var marker versionMarker
	return sonic.Unmarshal(raw, &marker) == nil && marker.Type != "" && marker.API != ""
}

// Describe 只解码选中渠道的记录，不从其他渠道补缺。
func (c *Catalog) Describe(ctx context.Context, modelID string) (port.ModelSpec, bool, error) {
	if err := ctx.Err(); err != nil {
		return port.ModelSpec{}, false, err
	}
	entry, ok := c.entries[strings.TrimSpace(modelID)]
	if !ok {
		return port.ModelSpec{}, false, nil
	}
	spec := decodeSpec(sonic.NoCopyRawMessage(entry.raw))
	spec.SourceProvider = entry.provider
	spec.Quote, spec.PricingIssue = modelQuote(entry.raw)
	return spec, true, nil
}

type versionMarker struct {
	Type string `json:"type"`
	API  string `json:"recommended_api"`
}

func modelQuote(record string) (port.PricingQuote, enum.PrefillPricingIssue) {
	node := ast.NewRaw(record)
	it, err := node.Properties()
	if err != nil {
		return port.PricingQuote{}, enum.PrefillInvalidPrice
	}
	var pair ast.Pair
	var cost sonic.NoCopyRawMessage
	for it.Next(&pair) {
		if !strings.EqualFold(pair.Key, costField) {
			continue
		}
		raw, err := pair.Value.Raw()
		if err != nil || cost != nil {
			return port.PricingQuote{}, enum.PrefillInvalidPrice
		}
		if issue := pricingKeyIssue(&pair.Value); issue != "" {
			return port.PricingQuote{}, issue
		}
		cost = sonic.NoCopyRawMessage(raw)
	}
	return buildV2Quote(cost)
}
