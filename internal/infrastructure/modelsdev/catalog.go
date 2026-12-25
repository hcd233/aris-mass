package modelsdev

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/common/ierr"
)

// Catalog 固定每个精确模型键的来源。单条记录延迟解码，错误不波及其他模型。
type Catalog struct{ entries map[string]catalogEntry }

type catalogEntry struct {
	provider string
	raw      sonic.NoCopyRawMessage
}

type catalogProvider struct {
	Models map[string]sonic.NoCopyRawMessage `json:"models"`
}

// ParseCatalog 校验结构后按官方优先、其余渠道名升序建立只读索引。
func ParseCatalog(raw []byte) (*Catalog, error) {
	var providers map[string]catalogProvider
	if !sonic.Valid(raw) {
		return nil, ierr.New(ierr.ErrDTOUnmarshal, "invalid models.dev catalog")
	}
	if err := sonic.Unmarshal(raw, &providers); err != nil {
		return nil, ierr.Wrap(ierr.ErrDTOUnmarshal, err, "parse models.dev catalog")
	}
	entries := make(map[string]catalogEntry)
	ordered := slices.Concat(constant.ModelsDevOfficialProviders, slices.Sorted(maps.Keys(providers)))
	var v2 bool
	for _, name := range ordered {
		provider := providers[name]
		delete(providers, name)
		if strings.TrimSpace(name) == "" {
			continue
		}
		for id, record := range provider.Models {
			if strings.TrimSpace(id) == "" {
				continue
			}
			if !v2 {
				v2 = isV2Record(record)
			}
			if _, exists := entries[id]; !exists {
				entries[id] = catalogEntry{provider: name, raw: record}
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
	spec := decodeSpec(entry.raw)
	spec.SourceProvider = entry.provider
	var item pricedModel
	if sonic.Unmarshal(entry.raw, &item) != nil {
		spec.PricingIssue = enum.PrefillInvalidPrice
	} else {
		spec.Quote, spec.PricingIssue = buildV2Quote(item.Cost)
	}
	return spec, true, nil
}

type versionMarker struct {
	Type string `json:"type"`
	API  string `json:"recommended_api"`
}

type pricedModel struct {
	Cost sonic.NoCopyRawMessage `json:"cost"`
}
