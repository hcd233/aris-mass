package query

import (
	"context"
	"github.com/hcd233/aris-mass/internal/common/constant"
	"slices"
	"strings"

	"go.uber.org/zap"

	"github.com/hcd233/aris-mass/internal/application/model/port"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"github.com/hcd233/aris-mass/internal/dto"
	"github.com/hcd233/aris-mass/internal/logger"
)

// prefillSpecHandler 从公开规格源导入表单初值（仅填充，永不自动改价）
type prefillSpecHandler struct {
	provider port.ModelSpecProvider
}

// NewPrefillSpecHandler 构造模型规格导入查询处理器
//
//   - provider：公开规格来源
func NewPrefillSpecHandler(provider port.ModelSpecProvider) port.PrefillSpecHandler {
	return &prefillSpecHandler{provider: provider}
}

// Handle 独立返回可用规格；任何报价问题都阻止整组规则导入。
func (h *prefillSpecHandler) Handle(ctx context.Context, q port.PrefillSpecQuery) (*port.PrefillSpecResult, error) {
	name := strings.TrimSpace(q.UpstreamModel)
	if name == "" {
		return &port.PrefillSpecResult{}, nil
	}
	spec, ok, err := h.provider.Describe(ctx, name)
	if err != nil || !ok {
		res := &port.PrefillSpecResult{}
		if err != nil {
			res.LookupIssue = enum.PrefillUnavailable
			logger.WithCtx(ctx).Warn("[ModelQuery] Model catalog unavailable", zap.String("upstreamModel", name))
		} else {
			logger.WithCtx(ctx).Debug("[ModelQuery] Model not listed", zap.String("upstreamModel", name))
		}
		return res, nil
	}
	res := &port.PrefillSpecResult{
		Found: true, SourceProvider: spec.SourceProvider,
		SpecIssues: spec.SpecIssues, PricingIssue: spec.PricingIssue,
	}
	if !slices.Contains(spec.SpecIssues, enum.PrefillContextLength) {
		res.ContextLength = spec.ContextLength
	}
	if !slices.Contains(spec.SpecIssues, enum.PrefillMaxOutputTokens) {
		res.MaxOutputTokens = spec.MaxOutputTokens
	}
	if !slices.Contains(spec.SpecIssues, enum.PrefillCapabilities) {
		res.InputModalities = spec.InputModalities
	}
	if !slices.Contains(spec.SpecIssues, enum.PrefillReasoningEfforts) {
		res.ReasoningEfforts = spec.ReasoningEfforts
	}
	if res.PricingIssue == "" {
		res.Rules, res.PricingIssue = tiersToRules(spec.Quote.Tiers, res.ContextLength)
	}
	if res.PricingIssue != "" {
		logger.WithCtx(ctx).Debug("[ModelQuery] Pricing not importable", zap.String("provider", spec.SourceProvider), zap.String("issue", string(res.PricingIssue)))
		return res, nil
	}
	res.Currency = enum.CurrencyUSD
	return res, nil
}

// tiersToRules 验证完整区间，避免用无条件默认规则掩盖无效末档。
func tiersToRules(tiers []port.PricingTier, contextLength int64) ([]dto.PricingRuleDTO, enum.PrefillPricingIssue) {
	if len(tiers) == 0 {
		return nil, enum.PrefillMissingPrice
	}
	if len(tiers) > constant.PricingMaxRules || tiers[0].ContextMin != 0 {
		return nil, enum.PrefillInvalidTiers
	}
	rules := make([]dto.PricingRuleDTO, len(tiers))
	for i, t := range tiers {
		rule := dto.PricingRuleDTO{ContextMin: t.ContextMin, InputPrice: t.Input, OutputPrice: t.Output,
			CacheCreationPrice: t.CacheCreation, CacheReadPrice: t.CacheRead, CacheCreation1hPrice: t.CacheCreation1h,
			CacheCreation30mPrice: t.CacheCreation30m, CacheCreation12hPrice: t.CacheCreation12h}
		if len(tiers) > 1 {
			rule.ContextMax = contextLength
			if i+1 < len(tiers) {
				rule.ContextMax = tiers[i+1].ContextMin
			}
			if rule.ContextMax <= rule.ContextMin {
				return nil, enum.PrefillInvalidTiers
			}
		}
		rules[i] = rule
	}
	if _, err := port.PricingFromDTO(&dto.PricingDTO{Currency: enum.CurrencyUSD, Rules: rules}); err != nil {
		return nil, enum.PrefillInvalidPrice
	}
	return rules, ""
}
