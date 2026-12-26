import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { DashboardCacheSavingsCurrency, DashboardCacheSavingsItem } from "@/lib/types";
import { CacheSavingsTable, sortCacheSavings } from "./cache-savings-panel";

vi.mock("@/lib/i18n", () => ({
  useT: () => (key: string, fallback?: string) => fallback ?? key,
}));

function item(overrides: Partial<DashboardCacheSavingsItem>): DashboardCacheSavingsItem {
  return {
    key: "gpt",
    name: "gpt",
    success: 1,
    comparable: 1,
    inputCost: 0.006,
    cacheReadCost: 0.0012,
    cacheWriteCost: 0.0025,
    uncachedInputCost: 0.02,
    netSavings: 0.0103,
    savingsRate: 0.3318,
    coverage: 1,
    ...overrides,
  };
}

function currency(groups: DashboardCacheSavingsItem[], total?: DashboardCacheSavingsItem) {
  return {
    currency: "USD",
    total:
      total ??
      item({
        key: "",
        name: "",
        success: groups.reduce((sum, g) => sum + g.success, 0),
        comparable: groups.reduce((sum, g) => sum + g.comparable, 0),
        uncachedInputCost: groups.reduce((sum, g) => sum + g.uncachedInputCost, 0),
        netSavings: groups.reduce((sum, g) => sum + g.netSavings, 0),
      }),
    groups,
  } satisfies DashboardCacheSavingsCurrency;
}

function render(currencies: DashboardCacheSavingsCurrency[]) {
  return renderToStaticMarkup(<CacheSavingsTable currencies={currencies} groupBy="model" />);
}

describe("CacheSavingsTable", () => {
  it("逐模型展示缓存命中率，区分零命中与无输入", () => {
    const html = render([
      currency([
        item({ key: "a", name: "model-a", cacheHitRate: 0.625 }),
        item({ key: "b", name: "model-b", cacheHitRate: 0 }),
        item({ key: "c", name: "model-c" }),
      ]),
    ]);
    expect(html).toContain("dashboard.kpi.cache_hit");
    const rows = html.split("<tbody")[1].split("</tr>");
    expect(rows[0]).toContain(">62.5%</td>");
    expect(rows[1]).toContain(">0%</td>");
    expect(rows[2]).toContain(">—</td>");
  });

  it("展示正负净节省与可空比率", () => {
    const html = render([
      currency([
        item({ key: "hit", name: "gpt-hit", netSavings: 0.0103 }),
        item({
          key: "write",
          name: "gpt-write",
          inputCost: 0,
          cacheReadCost: 0,
          cacheWriteCost: 0.005,
          uncachedInputCost: 0.002,
          netSavings: -0.003,
          savingsRate: -1.5,
          coverage: 0.5,
        }),
      ]),
    ]);
    expect(html).toContain("audit.cache_savings.actual");
    expect(html).toContain("$0.0097");
    expect(html).toContain("+$0.0103");
    expect(html).toContain("$-0.003");
    expect(html).toContain("text-destructive");
    expect(html).toContain("33.2%");
  });

  it("隐藏未计价分组和无可比样本的行，保留总覆盖率与零费用行", () => {
    const zero = item({
      key: "free",
      name: "free",
      inputCost: 0,
      cacheReadCost: 0,
      cacheWriteCost: 0,
      uncachedInputCost: 0,
      netSavings: 0,
      savingsRate: undefined,
    });
    const legacy = { ...zero, key: "legacy", name: "legacy", comparable: 0, coverage: 0 };
    const html = render([
      { ...currency([item({ name: "unpriced" })]), currency: "" },
      currency([legacy, zero], { ...zero, success: 2, coverage: 0.5 }),
    ]);
    expect(html).not.toContain("unpriced");
    expect(html).not.toContain("legacy");
    expect(html).toContain("50% (1/2)");
    expect(html).toContain("free");
    expect(html).toContain("$0");
    expect(html).not.toContain("+$0");
    expect(html).toContain("—");
  });

  it("没有数据或过滤后没有可比样本时只展示空态", () => {
    const legacy = item({ comparable: 0, coverage: 0 });
    for (const data of [[], [currency([legacy])], [currency([])]]) {
      const html = render(data);
      expect(html).toContain("audit.cache_savings.empty");
      expect(html).not.toContain("<table");
    }
  });
});

describe("sortCacheSavings", () => {
  it("默认升序让负节省排在最前，降序反之，同值稳定", () => {
    const rows = [
      item({ key: "b", netSavings: 5 }),
      item({ key: "a", netSavings: -3 }),
      item({ key: "c", netSavings: 5 }),
    ];
    expect(sortCacheSavings(rows, "asc").map((r) => r.key)).toEqual(["a", "b", "c"]);
    expect(sortCacheSavings(rows, "desc").map((r) => r.key)).toEqual(["b", "c", "a"]);
  });
});
