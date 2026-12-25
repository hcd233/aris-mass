import { describe, it, expect, vi } from "vitest";
import type { ModelSpecPrefillRsp, PricingDTO } from "@/lib/types";
import { emptyPricingRule } from "../pricing-rule";
import { applyPricingPrefill, createPrefillGuard } from "../prefill";

const rule = {
  ...emptyPricingRule(),
  input_price: 8,
  cache_creation_price: 10,
  cache_creation_30m_price: 10,
  cache_creation_12h_price: 20,
};
const good: ModelSpecPrefillRsp = {
  error: null,
  found: true,
  sourceProvider: "openai",
  pricing: { currency: "USD", rules: [rule] },
};

describe("定价导入", () => {
  it("拒绝整组报价，不触碰已有时段和手填价", () => {
    const old: PricingDTO = {
      currency: "USD",
      rules: [
        {
          ...rule,
          cache_creation_1h_price: 47,
          time_windows: [{ start: "00:00", end: "12:00", timezone: "UTC" }],
        },
        emptyPricingRule(),
      ],
    };
    const original = structuredClone(old);
    let current = old;
    const change = vi.fn((v: PricingDTO) => {
      current = v;
    });
    for (const bad of [
      { ...good, sourceProvider: undefined },
      { ...good, found: false },
      { ...good, pricing: undefined },
      { ...good, lookupIssue: "unavailable" as const },
      { ...good, pricing: { currency: "USD" as const, rules: [] } },
      { ...good, pricing: { currency: "" as const, rules: [rule] } },
      {
        ...good,
        pricing: { currency: "USD" as const, rules: [rule, { ...rule, input_price: NaN }] },
      },
      { ...good, pricing: { currency: "USD" as const, rules: Array(33).fill(rule) } },
    ])
      applyPricingPrefill(bad, change);
    for (const pricingIssue of [
      "unsupported_cache",
      "unsupported_unit",
      "unsupported_condition",
      "invalid_price",
      "invalid_tiers",
      "missing_price",
    ] as const)
      expect(applyPricingPrefill({ ...good, pricingIssue }, change)).toContain(pricingIssue);
    expect(change).not.toHaveBeenCalled();
    expect(current).toEqual(original);
  });
  it("完整报价只替换一次，规格问题不影响价格", () => {
    const change = vi.fn();
    applyPricingPrefill({ ...good, specIssues: ["reasoningEfforts"] }, change);
    expect(change).toHaveBeenCalledTimes(1);
    expect(change).toHaveBeenCalledWith(good.pricing);
  });
  it("明确免费可用，只有通用写价时不猜长档", () => {
    const change = vi.fn();
    const scalar = {
      currency: "USD" as const,
      rules: [{ ...emptyPricingRule(), cache_creation_price: 0.3 }],
    };
    expect(applyPricingPrefill({ ...good, pricing: scalar }, change)).toContain("generic");
    expect(change).toHaveBeenCalledWith(scalar);
    applyPricingPrefill(
      { ...good, pricing: { currency: "USD", rules: [emptyPricingRule()] } },
      change,
    );
    expect(change).toHaveBeenCalledTimes(2);
  });
  it("编辑后的迟到响应不覆盖草稿", async () => {
    const guard = createPrefillGuard();
    const ticket = guard.begin();
    const change = vi.fn();
    const request = Promise.resolve(good).then((r) => {
      if (guard.current(ticket)) applyPricingPrefill(r, change);
    });
    guard.invalidate();
    await request;
    expect(change).not.toHaveBeenCalled();
  });
});
