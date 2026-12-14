import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { DashboardCacheSavingsCurrency, DashboardCacheSavingsItem } from "@/lib/types";
import { TooltipProvider } from "@/components/ui/tooltip";
import { CacheSavingsDialog, CacheSavingsTable, sortCacheSavings } from "./cache-savings-panel";
import type { DashboardRange } from "./use-dashboard-range";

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
  return renderToStaticMarkup(<CacheSavingsTable currencies={currencies} />);
}

describe("CacheSavingsTable", () => {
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
    expect(html).toContain("+$0.0103");
    expect(html).toContain("$-0.003");
    expect(html).toContain("text-destructive");
    expect(html).toContain("33.2%");
  });

  it("零基准与无样本显示破折号而不是 0%", () => {
    const html = render([
      currency([
        item({
          key: "legacy",
          name: "legacy",
          comparable: 0,
          uncachedInputCost: 0,
          netSavings: 0,
          savingsRate: undefined,
          coverage: 0,
        }),
      ]),
    ]);
    expect(html).toContain("0/1");
    expect(html).toContain("\u2014");
  });

  it("无样本时展示空态", () => {
    expect(render([])).toContain("dashboard.cache_savings.empty");
  });
});

describe("CacheSavingsDialog", () => {
  it("入口是无文字圆形图标按钮，无障碍名称保留", () => {
    const range: DashboardRange = {
      key: "7d",
      customStart: "",
      customEnd: "",
      startTime: "2026-12-07T00:00:00Z",
      endTime: "2026-12-14T00:00:00Z",
      granularity: "day",
      spanDays: 7,
      scope: "7d",
      refreshToken: 0,
      refreshIntervalMs: 0,
      refreshCycle: 0,
      setRefreshIntervalMs: () => {},
      setRange: () => {},
      refresh: () => {},
    };
    const html = renderToStaticMarkup(
      <TooltipProvider>
        <CacheSavingsDialog range={range} />
      </TooltipProvider>,
    );
    expect(html).toMatch(/<button[^>]*aria-label="dashboard\.cache_savings\.open"/);
    expect(html).toContain("rounded-full");
    expect(html).not.toContain(">dashboard.cache_savings.open<");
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
