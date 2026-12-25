package enum

// PrefillSpecField 表示不能覆盖的表单字段。
type PrefillSpecField string

const (
	PrefillContextLength    PrefillSpecField = "contextLength"
	PrefillMaxOutputTokens  PrefillSpecField = "maxOutputTokens"
	PrefillCapabilities     PrefillSpecField = "capabilities"
	PrefillReasoningEfforts PrefillSpecField = "reasoningEfforts"
)

// PrefillPricingIssue 标记整组报价不可导入的原因。
type PrefillPricingIssue string

const (
	PrefillMissingPrice         PrefillPricingIssue = "missing_price"
	PrefillUnsupportedUnit      PrefillPricingIssue = "unsupported_unit"
	PrefillUnsupportedCondition PrefillPricingIssue = "unsupported_condition"
	PrefillUnsupportedCache     PrefillPricingIssue = "unsupported_cache"
	PrefillInvalidPrice         PrefillPricingIssue = "invalid_price"
	PrefillInvalidTiers         PrefillPricingIssue = "invalid_tiers"
)

// PrefillLookupIssue 区分目录故障与模型未收录。
type PrefillLookupIssue string

const PrefillUnavailable PrefillLookupIssue = "unavailable"
