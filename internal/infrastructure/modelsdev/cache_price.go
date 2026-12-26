package modelsdev

import (
	"cmp"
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
	standard, explicit cacheRate
}

type cacheRate struct {
	read  mo.Option[float64]
	write writePrice
}

func (r *cacheRate) overlay(next cacheRate) {
	r.read = cmp.Or(next.read, r.read)
	r.write = cmp.Or(next.write, r.write)
}

// 两种缓存各自继承；只有同一维度的有效价格一致时才能合为一价。
func (c cachePrice) compatible() bool {
	a, b := c.standard, c.explicit
	if a.read.IsPresent() && b.read.IsPresent() && a.read != b.read {
		return false
	}
	return a.write.shape == "" || b.write.shape == "" || a.write == b.write
}

func (c cachePrice) write() writePrice {
	return cmp.Or(c.standard.write, c.explicit.write)
}

type cacheFields struct {
	Read  sonic.NoCopyRawMessage `json:"read"`
	Write sonic.NoCopyRawMessage `json:"write"`
}

func (c cachePrice) apply(t *port.PricingTier) {
	t.CacheRead = c.standard.read.OrElse(c.explicit.read.OrEmpty())
	w := c.write()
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
	standard, issue := parseCacheRate(wire.cacheFields)
	if issue != "" {
		return cachePrice{}, issue
	}
	explicitRate, issue := parseCacheRate(explicit)
	result := cachePrice{standard: standard, explicit: explicitRate}
	if issue != "" || !result.compatible() {
		return cachePrice{}, enum.PrefillUnsupportedCache
	}
	return result, ""
}

func parseCacheRate(fields cacheFields) (cacheRate, enum.PrefillPricingIssue) {
	var rate cacheRate
	if len(fields.Read) > 0 {
		read, issue := readPrice(fields.Read)
		if issue != "" {
			return cacheRate{}, enum.PrefillUnsupportedCache
		}
		rate.read = mo.Some(read)
	}
	write, issue := parseWrite(fields.Write)
	rate.write = write
	return rate, issue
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
