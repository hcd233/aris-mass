import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { DashboardHarnessItem } from "@/lib/types";
import { TopRankingPanel } from "./top-ranking-panel";
import { HarnessEvaluationTable } from "./harness-evaluation";
import type { DashboardRange } from "./use-dashboard-range";

const view = vi.hoisted(() => ({ dimension: "harness", demo: false, query: vi.fn() }));
vi.mock("@/lib/i18n", () => ({ useT: () => (key: string) => key }));
vi.mock("@/lib/api-client", () => ({ api: {} }));
vi.mock("@/lib/theme", () => ({ useTheme: () => ({ theme: "anthropic" }) }));
vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({
    user: { id: 7, permission: view.demo ? "demo" : "user" },
    isAdmin: () => false,
    isDemo: () => view.demo,
  }),
}));
vi.mock("@/hooks/use-persistent-state", () => ({
  usePersistentState: (key: string, fallback: string) => [
    key === "dashboard.topDimension" ? view.dimension : fallback,
    vi.fn(),
  ],
}));
vi.mock("./overview-context", () => ({ useOverview: () => ({}) }));
vi.mock("./use-dashboard-query", () => ({
  useDashboardQuery: () => {
    view.query();
    return { loading: true, error: false };
  },
}));

const item: DashboardHarnessItem = {
  name: "Pi",
  sessions: 2,
  segments: 4,
  toolSessions: 1,
  toolSegments: 2,
  toolCalls: 6,
  batches: 3,
  multiCallBatches: 1,
  p50: 0,
  p90: 4,
  consecutiveRepeats: 1,
  countMismatchBatches: 0,
  idMismatchBatches: 1,
};

function render(items: DashboardHarnessItem[]) {
  return renderToStaticMarkup(<HarnessEvaluationTable items={items} />);
}

describe("Agent 分组的按需评测", () => {
  // 排行刷新且无旧数据时，入口仍需挂载，不能卸载正在查看的评测。
  it.each([
    ["harness", false, true],
    ["model", false, false],
    ["harness", true, false],
  ] as const)("维度 %s，演示账号 %s", (dimension, demo, shown) => {
    view.dimension = dimension;
    view.demo = demo;
    view.query.mockClear();
    const html = renderToStaticMarkup(
      <TopRankingPanel range={{ scope: "7d" } as DashboardRange} />,
    );
    expect(html.includes("dashboard.evaluation.open")).toBe(shown);
    expect(view.query).toHaveBeenCalledTimes(1);
  });
  it("按输入段与批次分别计算比率，数据警告不等于工具失败", () => {
    const html = render([item]);
    expect(html).toContain("1.5");
    expect(html).toContain("0.75");
    expect(html).toContain("33.33%");
    expect(html).toContain("dashboard.evaluation.integrity_hint");
    expect(html).toContain("dashboard.evaluation.id_mismatch");
  });
  it("无批次时不报 0% 或非有限数字，零调用的分位数保留为零", () => {
    const html = render([
      {
        ...item,
        toolCalls: 0,
        toolSessions: 0,
        toolSegments: 0,
        batches: 0,
        multiCallBatches: 0,
        p90: 0,
        consecutiveRepeats: 0,
        idMismatchBatches: 0,
      },
    ]);
    expect(html).toContain("—");
    expect(html).toContain(">0<");
    expect(html).not.toMatch(/NaN|Infinity/);
  });
  it("没有可评测的会话时展示独立空态", () => {
    expect(render([])).toContain("dashboard.evaluation.empty");
  });
});
