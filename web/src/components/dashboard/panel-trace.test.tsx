import { act } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, it, vi } from "vitest";
import { I18nProvider } from "@/lib/i18n";
import { ApiError } from "@/lib/api/core";
import { renderHook } from "../../../test/render-hook";
import { AnalysisPanel } from "@/components/shared/record-tabs";
import { Panel } from "./panel";
import { useDashboardQuery } from "./use-dashboard-query";

it("分析面板失败时保留原操作和本次编号", () => {
  const id = "11111111-1111-4111-8111-111111111111";
  const range = { startTime: "2026-12-25T00:00:00Z", endTime: "2026-12-26T00:00:00Z" };
  const html = renderToStaticMarkup(
    <I18nProvider>
      <AnalysisPanel
        range={range}
        heading="Metrics"
        query={{ loading: false, error: true, retry: vi.fn(), traceId: id }}
      >
        empty
      </AnalysisPanel>
    </I18nProvider>,
  );
  expect(html).toContain(id);
  expect(html).toContain("Retry");
});

const a = "11111111-1111-4111-8111-111111111111";
const b = "22222222-2222-4222-9222-222222222222";

it("过期结果不替换当前错误，重试恢复时清除编号", async () => {
  const old = Promise.withResolvers<number>();
  const load = vi
    .fn()
    .mockReturnValueOnce(old.promise)
    .mockRejectedValueOnce(new ApiError(503, "", b))
    .mockResolvedValueOnce(1);
  let key = "first";
  const query = await renderHook(() => useDashboardQuery(key, load));
  key = "second";
  await query.rerender();
  await act(async () => old.reject(new ApiError(503, "", a)));
  expect(query.current).toMatchObject({ error: true, traceId: b });
  await act(async () => query.current.retry());
  expect(query.current.data).toBe(1);
  expect(query.current.traceId).toBeUndefined();
});

it("只在可见错误上显示编号，保留已有数据时不打断", () => {
  const render = (empty: boolean) =>
    renderToStaticMarkup(
      <I18nProvider>
        <Panel title="QPS" empty={empty} error traceId={a} onRetry={() => {}}>
          data
        </Panel>
      </I18nProvider>,
    );
  expect(render(true)).toContain(a);
  expect(render(false)).not.toContain(a);
});
