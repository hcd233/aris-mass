import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { DashboardHarnessItem } from "@/lib/types";
import { HarnessEvaluationTable } from "./harness-evaluation";
vi.mock("@/lib/i18n", () => ({ useT: () => (key: string) => key }));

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

describe("按来源客户端比较工具调用", () => {
  it("按输入段与批次分别计算比率，数据警告不等于工具失败", () => {
    const html = render([item]);
    expect(html).toContain("1.5");
    expect(html).toContain("0.75");
    expect(html).toContain("33.33%");
    expect(html).toContain("harness.evaluation.integrity_hint");
    expect(html).toContain("harness.evaluation.id_mismatch");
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
    expect(render([])).toContain("harness.evaluation.empty");
  });
});
