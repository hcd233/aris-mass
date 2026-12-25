package modelsdev

import (
	"bytes"
	"math"
	"strconv"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

type priceFields struct {
	Price     sonic.NoCopyRawMessage `json:"price"`
	Cache     sonic.NoCopyRawMessage `json:"cache"`
	Reasoning sonic.NoCopyRawMessage `json:"reasoning"`
}

type textPrice struct {
	priceFields
	Unit      sonic.NoCopyRawMessage   `json:"unit"`
	Overrides []sonic.NoCopyRawMessage `json:"overrides"`
}

type modelCost struct {
	Text        textCost                 `json:"text"`
	Multipliers []sonic.NoCopyRawMessage `json:"multipliers"`
}

func readPrice(raw sonic.NoCopyRawMessage) (float64, enum.PrefillPricingIssue) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == constant.NullJSONLiteral {
		return 0, enum.PrefillMissingPrice
	}
	value, err := strconv.ParseFloat(string(raw), constant.PricingParseBitSize)
	// ParseFloat 对 1e-400 等输入可能无错返回 0，不能把它当作明确免费。
	if value == 0 {
		mantissa := raw
		if i := bytes.IndexAny(raw, exponentMarkers); i >= 0 {
			mantissa = raw[:i]
		}
		if bytes.ContainsAny(mantissa, nonZeroDigits) {
			return 0, enum.PrefillInvalidPrice
		}
	}
	invalid := err != nil || value < 0 || math.IsNaN(value) || value > float64(constant.PricingMaxPriceMicro)/1e6
	if invalid || (value > 0 && math.Round(value*1e6) == 0) {
		return 0, enum.PrefillInvalidPrice
	}
	return value, ""
}

func tokenUnit(raw sonic.NoCopyRawMessage) bool {
	return len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte(`"token"`))
}

func buildV2Quote(raw sonic.NoCopyRawMessage) (port.PricingQuote, enum.PrefillPricingIssue) {
	var cost modelCost
	if len(raw) == 0 {
		return port.PricingQuote{}, enum.PrefillMissingPrice
	}
	if sonic.Unmarshal(raw, &cost) != nil {
		return port.PricingQuote{}, enum.PrefillInvalidPrice
	}
	in, out := cost.Text.Input, cost.Text.Output
	if !tokenUnit(in.Unit) || !tokenUnit(out.Unit) {
		return port.PricingQuote{}, enum.PrefillUnsupportedUnit
	}
	input, issue := readPrice(in.Price)
	if issue != "" {
		return port.PricingQuote{}, issue
	}
	output, issue := readPrice(out.Price)
	if issue != "" {
		return port.PricingQuote{}, issue
	}
	cache, issue := parseCache(in.Cache)
	if issue != "" {
		return port.PricingQuote{}, issue
	}
	base := port.PricingTier{Input: input, Output: output}
	cache.apply(&base)
	if affectsStandard(cost.Multipliers) {
		return port.PricingQuote{}, enum.PrefillUnsupportedCondition
	}
	if len(out.Reasoning) > 0 {
		reason, code := readPrice(out.Reasoning)
		if code != "" || reason != output {
			return port.PricingQuote{}, enum.PrefillUnsupportedCondition
		}
	}
	inputs, issue := parseOverrides(in, cache)
	if issue != "" {
		return port.PricingQuote{}, issue
	}
	outputs, issue := parseOverrides(out, cachePrice{})
	if issue != "" {
		return port.PricingQuote{}, issue
	}
	tiers, issue := mergeTiers(base, inputs, outputs)
	return port.PricingQuote{Tiers: tiers}, issue
}

type textCost struct {
	Input  textPrice `json:"input"`
	Output textPrice `json:"output"`
}
