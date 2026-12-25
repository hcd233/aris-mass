import type { ModelSpecPrefillRsp, PricingDTO, PricingRuleDTO } from "@/lib/types";

export function createPrefillGuard() {
  let revision = 0;
  return {
    begin: () => ++revision,
    invalidate: () => {
      revision++;
    },
    current: (ticket: number) => ticket === revision,
  };
}

export function lookupFailure(rsp: ModelSpecPrefillRsp): string | undefined {
  if (rsp.lookupIssue || rsp.error) return "models.prefill_unavailable";
  if (!rsp.found) return "models.autofill_miss";
  if (!rsp.sourceProvider?.trim()) return "models.prefill_stale";
}

function validRule(rule: PricingRuleDTO) {
  const valid = (value: number) => Number.isFinite(value) && value >= 0 && value <= 1_000_000;
  return (
    !!rule &&
    [rule.input_price, rule.output_price, rule.cache_creation_price, rule.cache_read_price].every(
      valid,
    ) &&
    [
      rule.cache_creation_1h_price,
      rule.cache_creation_30m_price,
      rule.cache_creation_12h_price,
    ].every((v) => v === undefined || valid(v))
  );
}

export function applyPricingPrefill(
  rsp: ModelSpecPrefillRsp,
  onChange: (p: PricingDTO) => void,
): string {
  const failure = lookupFailure(rsp);
  if (failure) return failure;
  if (rsp.pricingIssue) return `upstream.pricing.${rsp.pricingIssue}`;
  const rules = rsp.pricing?.rules;
  if (!Array.isArray(rules) || !rules.length) return "upstream.pricing.missing_price";
  if (rsp.pricing?.currency !== "USD" || rules.length > 32 || !rules.every(validRule))
    return "upstream.pricing.invalid_price";
  onChange({ currency: "USD", rules });
  const generic = rules.some(
    (r) =>
      r.cache_creation_price > 0 &&
      !r.cache_creation_1h_price &&
      r.cache_creation_30m_price === undefined &&
      r.cache_creation_12h_price === undefined,
  );
  return generic ? "upstream.pricing.generic" : "upstream.pricing.fetch_filled";
}
