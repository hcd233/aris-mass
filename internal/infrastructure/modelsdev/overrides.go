package modelsdev

import (
	"bytes"
	"maps"
	"slices"
	"strconv"

	"github.com/bytedance/sonic"
	"github.com/samber/mo"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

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
	byStart := make(map[int64]priceOverride)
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
		// 覆盖档未声明推理价时，仍须与基础档的独立推理价比较。
		if len(v.Reasoning) == 0 {
			v.Reasoning = side.Reasoning
		}
		o, issue := parseOverride(start, v, base)
		if issue != "" {
			return nil, issue
		}
		if prev, ok := byStart[start]; ok && prev != o {
			return nil, enum.PrefillInvalidTiers
		}
		byStart[start] = o
	}
	out := make([]priceOverride, 0, len(byStart))
	for _, start := range slices.Sorted(maps.Keys(byStart)) {
		out = append(out, byStart[start])
	}
	return out, ""
}

// 每侧仅应用当前命中的覆盖，不能把上一个同侧覆盖的字段残留到下一档。
func mergeTiers(base port.PricingTier, input, output []priceOverride) ([]port.PricingTier, enum.PrefillPricingIssue) {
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
	var in, out priceOverride
	for _, start := range slices.Sorted(maps.Keys(bounds)) {
		if len(input) > 0 && input[0].start == start {
			in, input = input[0], input[1:]
		}
		if len(output) > 0 && output[0].start == start {
			out, output = output[0], output[1:]
		}
		tier := base
		tier.ContextMin = start
		tier.Input = in.price.OrElse(base.Input)
		tier.Output = out.price.OrElse(base.Output)
		if out.reasoning.OrElse(tier.Output) != tier.Output {
			return nil, enum.PrefillUnsupportedCondition
		}
		in.cache.apply(&tier)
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

func parseOverride(start int64, v conditionalPrice, base cachePrice) (priceOverride, enum.PrefillPricingIssue) {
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
	if issue != "" {
		return priceOverride{}, issue
	}
	shape := o.cache.write.shape
	if shape != "" && base.write.shape != "" && shape != base.write.shape {
		return priceOverride{}, enum.PrefillUnsupportedCache
	}
	return o, ""
}
