package modelsdev

import (
	"bytes"
	"cmp"
	"maps"
	"slices"
	"strconv"

	"github.com/bytedance/sonic"
	"github.com/samber/mo"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type basePrices struct {
	input, output float64
	reasoning     mo.Option[float64]
	cache         cachePrice
}

type priceOverride struct {
	start     int64
	price     mo.Option[float64]
	reasoning mo.Option[float64]
	cache     cachePrice
}

// excluded 仅表示可证明不适用于普通同步、全球、默认服务层的条件。
func classifyWhen(raw sonic.NoCopyRawMessage) (start int64, excluded bool, issue enum.PrefillPricingIssue) {
	fields := map[string]sonic.NoCopyRawMessage{}
	if sonic.Unmarshal(raw, &fields) != nil || len(fields) == 0 {
		return 0, false, enum.PrefillUnsupportedCondition
	}
	for key, condition := range fields {
		if excludesStandard(key, condition) {
			return 0, true, ""
		}
	}
	if len(fields) != 1 || fields["context"] == nil {
		return 0, false, enum.PrefillUnsupportedCondition
	}
	limits := map[string]sonic.NoCopyRawMessage{}
	if sonic.Unmarshal(fields["context"], &limits) != nil || len(limits) != 1 {
		return 0, false, enum.PrefillInvalidTiers
	}
	for op, v := range limits {
		if op != greaterThan && op != atLeast {
			return 0, false, enum.PrefillUnsupportedCondition
		}
		n, err := strconv.ParseInt(string(bytes.TrimSpace(v)), decimalBase, constant.PricingParseBitSize)
		if err != nil || n < 0 || n > maxSafeInteger {
			return 0, false, enum.PrefillInvalidTiers
		}
		if op == greaterThan {
			n++
		}
		if n > maxSafeInteger {
			return 0, false, enum.PrefillInvalidTiers
		}
		return n, false, ""
	}
	return 0, false, enum.PrefillInvalidTiers
}

func excludesStandard(key string, raw sonic.NoCopyRawMessage) bool {
	f := map[string]sonic.NoCopyRawMessage{}
	if sonic.Unmarshal(raw, &f) != nil || len(f) != 1 {
		return false
	}
	value := string(bytes.TrimSpace(f["equals"]))
	switch key {
	case batchField:
		return value == trueLiteral
	case serviceTierField:
		return slices.Contains([]string{`"priority"`, `"flex"`, `"fast"`, `"ultrafast"`, `"standby"`}, value)
	case regionField:
		if value != "" {
			var region string
			return sonic.Unmarshal(f["equals"], &region) == nil && region != "" && region != globalRegion
		}
		var regions []string
		if sonic.Unmarshal(f["in"], &regions) != nil || len(regions) == 0 {
			return false
		}
		return !slices.Contains(regions, globalRegion) && !slices.Contains(regions, "")
	case negatedField:
		region := map[string]sonic.NoCopyRawMessage{}
		if sonic.Unmarshal(f[regionField], &region) != nil || len(region) != 1 {
			return false
		}
		return string(bytes.TrimSpace(region["equals"])) == `"global"`
	}
	return false
}

func affectsStandard(multipliers []sonic.NoCopyRawMessage) bool {
	for _, m := range multipliers {
		var mult multiplier
		if sonic.Unmarshal(m, &mult) != nil {
			return true
		}
		_, excluded, _ := classifyWhen(mult.When)
		if excluded {
			continue
		}
		// 仅作用于其他计量维度的倍率与文本无关。
		factors := map[string]sonic.NoCopyRawMessage{}
		if sonic.Unmarshal(mult.Factor, &factors) != nil || len(factors) == 0 {
			return true
		}
		for field := range factors {
			switch field {
			case audioCost, imageCost, videoCost, searchCost:
				continue
			default:
				return true
			}
		}
	}
	return false
}

func parseOverrides(side textPrice, base cachePrice) ([]priceOverride, enum.PrefillPricingIssue) {
	out := []priceOverride{}
	writeShape := base.write().shape
	for _, raw := range side.Overrides {
		var v conditionalPrice
		if sonic.Unmarshal(raw, &v) != nil {
			return nil, enum.PrefillUnsupportedCondition
		}
		start, excluded, issue := classifyWhen(v.When)
		if issue != "" {
			return nil, issue
		}
		if excluded {
			continue
		}
		// 缺省单位继承基础档，显式单位必须仍为 token。
		if !tokenUnit(v.Unit) {
			return nil, enum.PrefillUnsupportedUnit
		}
		o, issue := parseOverride(start, v)
		if issue != "" {
			return nil, issue
		}
		if shape := o.cache.write().shape; shape != "" {
			if writeShape != "" && shape != writeShape {
				return nil, enum.PrefillUnsupportedCache
			}
			writeShape = shape
		}
		// 同阈定义冲突仍拒绝；重复的相同定义必须保留最后一次出现的位置。
		idx := slices.IndexFunc(out, func(p priceOverride) bool { return p.start == start })
		if idx >= 0 {
			if out[idx] != o {
				return nil, enum.PrefillInvalidTiers
			}
			out = slices.Delete(out, idx, idx+1)
		}
		if len(out) >= constant.PricingMaxRules {
			return nil, enum.PrefillInvalidTiers
		}
		out = append(out, o)
	}
	return out, ""
}

// 只对下界排序。每档从基础价重新按源顺序应用所有命中的嵌套覆盖。
func mergeTiers(base basePrices, input, output []priceOverride) ([]port.PricingTier, enum.PrefillPricingIssue) {
	bounds := map[int64]bool{0: true}
	for _, o := range input {
		bounds[o.start] = true
	}
	for _, o := range output {
		bounds[o.start] = true
	}
	if len(bounds) > constant.PricingMaxRules {
		return nil, enum.PrefillInvalidTiers
	}
	tiers := make([]port.PricingTier, 0, len(bounds))
	for _, start := range slices.Sorted(maps.Keys(bounds)) {
		tier := port.PricingTier{ContextMin: start, Input: base.input, Output: base.output}
		cache := base.cache
		for _, in := range input {
			if in.start <= start {
				tier.Input = in.price.OrElse(tier.Input)
				cache.standard.overlay(in.cache.standard)
				cache.explicit.overlay(in.cache.explicit)
			}
		}
		if !cache.compatible() {
			return nil, enum.PrefillUnsupportedCache
		}
		cache.apply(&tier)
		reasoning := base.reasoning
		for _, out := range output {
			if out.start <= start {
				tier.Output = out.price.OrElse(tier.Output)
				reasoning = cmp.Or(out.reasoning, reasoning)
			}
		}
		if reasoning.OrElse(tier.Output) != tier.Output {
			return nil, enum.PrefillUnsupportedCondition
		}
		tiers = append(tiers, tier)
	}
	return tiers, ""
}

type multiplier struct {
	When   sonic.NoCopyRawMessage `json:"when"`
	Factor sonic.NoCopyRawMessage `json:"factor"`
}

type conditionalPrice struct {
	priceFields
	When sonic.NoCopyRawMessage `json:"when"`
}

func parseOverride(start int64, v conditionalPrice) (priceOverride, enum.PrefillPricingIssue) {
	var issue enum.PrefillPricingIssue
	o := priceOverride{start: start}
	if len(v.Price) > 0 {
		price, errCode := readPrice(v.Price)
		if errCode != "" {
			return priceOverride{}, enum.PrefillInvalidPrice
		}
		o.price = mo.Some(price)
	}
	if len(v.Reasoning) > 0 {
		price, errCode := readPrice(v.Reasoning)
		if errCode != "" {
			return priceOverride{}, enum.PrefillInvalidPrice
		}
		o.reasoning = mo.Some(price)
	}
	o.cache, issue = parseCache(v.Cache)
	return o, issue
}
