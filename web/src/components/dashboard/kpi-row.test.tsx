import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { DashboardRange } from "./use-dashboard-range";
import { KpiRow } from "./kpi-row";

vi.mock("@/lib/i18n", () => ({
  useI18n: () => ({ t: (key: string) => key, locale: "zh" }),
  useT: () => (key: string) => key,
}));

vi.mock("@/components/dashboard/overview-context", () => ({
  useOverview: () => ({ data: null, loading: false }),
}));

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

describe("KpiRow", () => {
  it("缓存成本按钮放在迷你曲线之前，使各卡曲线贴底对齐", () => {
    const html = renderToStaticMarkup(<KpiRow range={range} />);
    const cards = html.split('data-slot="card"').slice(1);
    expect(cards).toHaveLength(6);
    const cacheCard = cards.find((card) => card.includes("dashboard.cache_savings.cta")) as string;
    expect(cacheCard).toBeDefined();
    const ctaIndex = cacheCard.indexOf("dashboard.cache_savings.cta");
    const sparklineIndex = cacheCard.indexOf('class="h-6');
    expect(sparklineIndex).toBeGreaterThan(ctaIndex);
  });
});
