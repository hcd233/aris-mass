import { act } from "react";
import { expect, it, vi } from "vitest";
import { api, ApiError } from "@/lib/api-client";
import { renderHook } from "../../../test/render-hook";
import { useRuntimeMetrics } from "./use-runtime-metrics";

vi.mock("@/hooks/use-auto-refresh", () => ({
  useAutoRefresh: (_ms: number, poll: () => Promise<void>) => ({ cycle: 1, refreshNow: poll }),
}));
vi.mock("@/hooks/use-persistent-state", () => ({
  usePersistentState: (_key: string, init: unknown) => [init, vi.fn()],
}));

it("重试开始隐藏监控上次的请求编号", async () => {
  const id = "11111111-1111-4111-8111-111111111111";
  const retry = Promise.withResolvers<Awaited<ReturnType<typeof api.getRuntimeMetrics>>>();
  const fetch = vi
    .spyOn(api, "getRuntimeMetrics")
    .mockRejectedValueOnce(new ApiError(503, "", id))
    .mockReturnValueOnce(retry.promise);
  try {
    const view = await renderHook(() => useRuntimeMetrics());
    expect(view.current.traceId).toBe(id);
    await act(async () => {
      void view.current.refreshNow();
    });
    expect(view.current.traceId).toBeUndefined();
    await act(async () => retry.reject(new TypeError("offline")));
    expect(view.current.traceId).toBeUndefined();
  } finally {
    fetch.mockRestore();
  }
});
