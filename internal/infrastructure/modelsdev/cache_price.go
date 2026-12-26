package modelsdev

import (
	"strings"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/samber/lo"
	"github.com/samber/mo"
)

// shape 保留原始短档及长档的存在性，不能用金额推断是否配置。
type writePrice struct {
	shape       string
	short, long float64
}
type cachePrice struct {
	read  mo.Option[float64]
	write writePrice
}

type cacheFields struct {
	Read  sonic.NoCopyRawMessage `json:"read"`
	Write sonic.NoCopyRawMessage `json:"write"`
}

func (c cachePrice) apply(t *port.PricingTier) {
	t.CacheRead = c.read.OrElse(t.CacheRead)
	w := c.write
	if w.shape == "" {
		return
	}
	t.CacheCreation = w.short
	switch w.shape {
	case cachePair1h:
		t.CacheCreation1h = w.long
	case cache30m, cachePair12h:
		t.CacheCreation30m = lo.ToPtr(w.short)
		if w.shape == cachePair12h {
			t.CacheCreation12h = lo.ToPtr(w.long)
		}
	}
}

// 结构体解码会覆盖同名键，必须先检查 cache 及其 explicit 子对象。
func uniqueCacheKeys(raw sonic.NoCopyRawMessage) bool {
	node := ast.NewRaw(string(raw))
	it, err := node.Properties()
	if err != nil {
		return false
	}
	seen := make(map[string]bool)
	var field ast.Pair
	for it.Next(&field) {
		key := strings.ToLower(field.Key)
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func parseCache(raw sonic.NoCopyRawMessage) (cachePrice, enum.PrefillPricingIssue) {
	if len(raw) == 0 {
		return cachePrice{}, ""
	}
	var wire cacheWithExplicit
	if !uniqueCacheKeys(raw) || sonic.Unmarshal(raw, &wire) != nil {
		return cachePrice{}, enum.PrefillUnsupportedCache
	}
	var explicit cacheFields
	if len(wire.Explicit) > 0 && (!uniqueCacheKeys(wire.Explicit) || sonic.Unmarshal(wire.Explicit, &explicit) != nil) {
		return cachePrice{}, enum.PrefillUnsupportedCache
	}
	var result cachePrice
	for _, fields := range []cacheFields{wire.cacheFields, explicit} {
		if len(fields.Read) > 0 {
			read, issue := readPrice(fields.Read)
			if issue != "" || result.read.OrElse(read) != read {
				return cachePrice{}, enum.PrefillUnsupportedCache
			}
			result.read = mo.Some(read)
		}
		if len(fields.Write) == 0 {
			continue
		}
		write, issue := parseWrite(fields.Write)
		if issue != "" || (result.write.shape != "" && result.write != write) {
			return cachePrice{}, enum.PrefillUnsupportedCache
		}
		result.write = write
	}
	return result, ""
}

// v1 取源对象首个 TTL。按原文迭代，避免 map 乱序或吞掉重复键。
func parseWrite(raw sonic.NoCopyRawMessage) (writePrice, enum.PrefillPricingIssue) {
	if len(raw) == 0 {
		return writePrice{}, ""
	}
	if raw[0] != '{' {
		value, issue := readPrice(raw)
		if issue != "" {
			return writePrice{}, enum.PrefillUnsupportedCache
		}
		return writePrice{shape: scalarWrite, short: value}, ""
	}
	node := ast.NewRaw(string(raw))
	it, err := node.Properties()
	if err != nil {
		return writePrice{}, enum.PrefillUnsupportedCache
	}
	var w writePrice
	var pair ast.Pair
	for it.Next(&pair) {
		data, err := pair.Value.Raw()
		if err != nil {
			return writePrice{}, enum.PrefillUnsupportedCache
		}
		value, issue := readPrice(sonic.NoCopyRawMessage(data))
		if issue != "" {
			return writePrice{}, enum.PrefillUnsupportedCache
		}
		switch {
		case w.shape == "" && (pair.Key == cache5m || pair.Key == cache30m):
			w.shape, w.short = pair.Key, value
		case w.shape == cache5m && pair.Key == cache1h && value > 0:
			w.shape, w.long = cachePair1h, value
		case w.shape == cache30m && pair.Key == cache12h:
			w.shape, w.long = cachePair12h, value
		default:
			return writePrice{}, enum.PrefillUnsupportedCache
		}
	}
	if w.shape == "" {
		return writePrice{}, enum.PrefillUnsupportedCache
	}
	return w, ""
}

type cacheWithExplicit struct {
	cacheFields
	Explicit sonic.NoCopyRawMessage `json:"explicit"`
}
