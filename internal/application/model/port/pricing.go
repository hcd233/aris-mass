package port

import (
	"github.com/samber/lo"

	"github.com/hcd233/aris-mass/internal/domain/llmproxy/vo"
	"github.com/hcd233/aris-mass/internal/dto"
)

// PricingFromDTO wire 定价 → 值对象；校验统一走 vo.NewPricing（错误为 ErrValidation → 422）。
// 放在 application port 层：handler 只依赖 application，不得直触 domain。
//
//   - d：wire 定价（nil=未计价）
func PricingFromDTO(d *dto.PricingDTO) (vo.Pricing, error) {
	if d == nil {
		return vo.Pricing{}, nil
	}
	rules := lo.Map(d.Rules, func(r dto.PricingRuleDTO, _ int) vo.PricingRule {
		return vo.PricingRule{
			TimeWindows: lo.Map(r.TimeWindows, func(w dto.TimeWindowDTO, _ int) vo.TimeWindow {
				return vo.TimeWindow{Days: w.Days, Start: w.Start, End: w.End, Timezone: w.Timezone}
			}),
			ContextMin:          r.ContextMin,
			ContextMax:          r.ContextMax,
			InputMicro:          dto.PriceMicroFromDisplay(r.InputPrice),
			OutputMicro:         dto.PriceMicroFromDisplay(r.OutputPrice),
			CacheCreateMicro:    dto.PriceMicroFromDisplay(r.CacheCreationPrice),
			CacheCreate1hMicro:  dto.PriceMicroFromDisplay(r.CacheCreation1hPrice),
			CacheCreate30mMicro: priceMicroFromDisplayPtr(r.CacheCreation30mPrice),
			CacheCreate12hMicro: priceMicroFromDisplayPtr(r.CacheCreation12hPrice),
			CacheReadMicro:      dto.PriceMicroFromDisplay(r.CacheReadPrice),
		}
	})
	return vo.NewPricing(d.Currency, rules)
}

// PricingToDTO 值对象 → wire 定价（未计价返回 nil，响应省略字段）。
func PricingToDTO(p vo.Pricing) *dto.PricingDTO {
	if !p.IsPriced() {
		return nil
	}
	return &dto.PricingDTO{
		Currency: p.Currency(),
		Rules: lo.Map(p.Rules(), func(r vo.PricingRule, _ int) dto.PricingRuleDTO {
			return dto.PricingRuleDTO{
				TimeWindows: lo.Map(r.TimeWindows, func(w vo.TimeWindow, _ int) dto.TimeWindowDTO {
					return dto.TimeWindowDTO{Days: w.Days, Start: w.Start, End: w.End, Timezone: w.Timezone}
				}),
				ContextMin:            r.ContextMin,
				ContextMax:            r.ContextMax,
				InputPrice:            dto.PriceDisplayFromMicro(r.InputMicro),
				OutputPrice:           dto.PriceDisplayFromMicro(r.OutputMicro),
				CacheCreationPrice:    dto.PriceDisplayFromMicro(r.CacheCreateMicro),
				CacheCreation1hPrice:  dto.PriceDisplayFromMicro(r.CacheCreate1hMicro),
				CacheCreation30mPrice: priceDisplayFromMicroPtr(r.CacheCreate30mMicro),
				CacheCreation12hPrice: priceDisplayFromMicroPtr(r.CacheCreate12hMicro),
				CacheReadPrice:        dto.PriceDisplayFromMicro(r.CacheReadMicro),
			}
		}),
	}
}

func priceMicroFromDisplayPtr(v *float64) *int64 {
	if v == nil {
		return nil
	}
	micro := dto.PriceMicroFromDisplay(*v)
	return &micro
}

func priceDisplayFromMicroPtr(micro *int64) *float64 {
	if micro == nil {
		return nil
	}
	display := dto.PriceDisplayFromMicro(*micro)
	return &display
}
