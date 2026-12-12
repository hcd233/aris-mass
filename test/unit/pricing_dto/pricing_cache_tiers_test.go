package pricing_dto

import (
	"testing"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/dto"
)

// TestPricingDTOOptionalCacheTiers 验证 Responses 30m/12h 写入价区分省略与显式零价。
func TestPricingDTOOptionalCacheTiers(t *testing.T) {
	t.Parallel()
	zero, price := 0.0, 2.5

	omitted, err := port.PricingFromDTO(&dto.PricingDTO{
		Currency: "USD",
		Rules:    []dto.PricingRuleDTO{{InputPrice: 1, CacheCreationPrice: 1.25}},
	})
	if err != nil {
		t.Fatalf("PricingFromDTO(omitted): %v", err)
	}
	omittedDTO := port.PricingToDTO(omitted)
	if omittedDTO.Rules[0].CacheCreation30mPrice != nil || omittedDTO.Rules[0].CacheCreation12hPrice != nil {
		t.Fatalf("省略字段不应被补零: %+v", omittedDTO.Rules[0])
	}

	explicit, err := port.PricingFromDTO(&dto.PricingDTO{
		Currency: "USD",
		Rules: []dto.PricingRuleDTO{{
			InputPrice: 1, CacheCreationPrice: 1.25,
			CacheCreation30mPrice: &zero, CacheCreation12hPrice: &price,
		}},
	})
	if err != nil {
		t.Fatalf("PricingFromDTO(explicit): %v", err)
	}
	explicitDTO := port.PricingToDTO(explicit)
	if explicitDTO.Rules[0].CacheCreation30mPrice == nil || *explicitDTO.Rules[0].CacheCreation30mPrice != 0 {
		t.Fatalf("显式 0 应保留: %+v", explicitDTO.Rules[0])
	}
	if explicitDTO.Rules[0].CacheCreation12hPrice == nil || *explicitDTO.Rules[0].CacheCreation12hPrice != 2.5 {
		t.Fatalf("12h 价格应保留: %+v", explicitDTO.Rules[0])
	}

	negative := -1.0
	if _, err := port.PricingFromDTO(&dto.PricingDTO{
		Currency: "USD",
		Rules:    []dto.PricingRuleDTO{{InputPrice: 1, CacheCreation30mPrice: &negative}},
	}); err == nil {
		t.Fatal("负分档价应被拒绝")
	}
}
