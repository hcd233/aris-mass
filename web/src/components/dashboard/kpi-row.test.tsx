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
  it("六项指标只展示数据和曲线，不再嵌入操作按钮", () => {
    const html = renderToStaticMarkup(<KpiRow range={range} />);
    expect(html.split("<dt").slice(1)).toHaveLength(6);
    expect(html).toContain("dashboard.kpi.cache_hit");
    expect(html).not.toContain("<button");
  });
});
