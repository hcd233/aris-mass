import { act } from "react";
import { toast } from "sonner";
import { afterEach, expect, it, vi } from "vitest";
import { useAuditList } from "@/app/(dashboard)/audit/use-audit-list";
import type { AuditListParams } from "@/lib/api/audit-query";
import { renderHook, stubLocalStorage } from "./render-hook";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

async function renderAudit(persistKey: string, persistPagination = true) {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-20T08:00:00Z"));
  const storage = stubLocalStorage();
  storage.set(`${persistKey}.filters`, JSON.stringify([{ key: null, value: "trace 1" }]));
  storage.set(`${persistKey}.page`, "4");
  storage.set(`${persistKey}.pageSize`, "50");
  const signals: AbortSignal[] = [];
  const list = vi.fn(async ({ page, pageSize }: AuditListParams, signal: AbortSignal) => {
    signals.push(signal);
    return { logs: [page], pageInfo: { page, pageSize, total: 500 } };
  });
  const hook = await renderHook(() =>
    useAuditList({
      persistKey,
      persistPagination,
      list,
      errorTitle: "error",
      placeholder: "query",
      facets: [{ key: "status", label: "状态" }],
      loadOptions: async ({ field, startTime }) => [field, startTime],
    }),
  );
  return { hook, list, signals, storage };
}

it("恢复筛选和每页条数但从首页加载，翻页后追加筛选回到首页", async () => {
  const { hook, list, storage } = await renderAudit("dashboard.cronAudit");
  expect(list).toHaveBeenCalledTimes(1);
  expect(list.mock.calls[0][0]).toEqual({
    page: 1,
    pageSize: 50,
    query: "trace 1",
    sort: "desc",
    sortField: "created_at",
    startTime: "2026-12-19T08:00:00.000Z",
    endTime: "2026-12-20T08:00:00.000Z",
  });
  await act(async () => hook.current.onPageChange(3, 100));
  expect(storage.get("dashboard.cronAudit.page")).toBe("3");
  await act(async () => hook.current.filterBar.addToken({ key: "status", value: "failed" }));
  expect(list).toHaveBeenCalledTimes(3);
  expect(list.mock.calls[2][0]).toMatchObject({
    page: 1,
    pageSize: 100,
    query: "trace 1",
    filter: "status:failed",
  });
  expect(storage.get("dashboard.cronAudit.page")).toBe("1");
});

it("切换到自定义时间后列表和选项都用新范围，清空筛选不回退时间", async () => {
  const { hook, list } = await renderAudit("dashboard.demoAccessAudit");
  const options = () => hook.current.filterBar.loadOptions(hook.current.filterBar.facets[0]);
  await act(async () => {
    expect(await options()).toEqual(["status", "2026-12-19T08:00:00.000Z"]);
  });
  await act(async () => hook.current.onPageChange(2, 50));
  const startTime = "2026-10-10T00:00:00.000Z";
  const endTime = "2026-10-10T23:59:59.999Z";
  await act(async () => hook.current.timeRange.onChange("custom", startTime, endTime));
  expect(list).toHaveBeenCalledTimes(3);
  expect(list.mock.calls[2][0]).toMatchObject({ page: 1, query: "trace 1", startTime, endTime });
  await act(async () => {
    expect(await options()).toEqual(["status", startTime]);
  });
  await act(async () => hook.current.filterBar.clearTokens());
  expect(list.mock.calls[3][0]).toMatchObject({ page: 1, query: undefined, startTime, endTime });
});

it("上个时间范围的选项晚到时不能覆盖新范围的缓存", async () => {
  const { hook } = await renderAudit("dashboard.demoAccessAudit");
  const old = Promise.withResolvers<string[]>();
  const bar = hook.current.filterBar;
  let first!: Promise<string[]>;
  await act(async () => {
    first = bar.loadOptions({ ...bar.facets[0], options: () => old.promise });
  });
  await act(async () => hook.current.timeRange.onChange("1h", "", ""));
  const options = () => hook.current.filterBar.loadOptions(hook.current.filterBar.facets[0]);
  await act(async () => {
    const expected = ["status", "2026-12-20T07:00:00.000Z"];
    expect(await options()).toEqual(expected);
    old.resolve(["outdated"]);
    await first;
    expect(await options()).toEqual(expected);
  });
});

it("时间范围解析失败仍走分页错误提示，保留上一次的列表", async () => {
  const error = vi.spyOn(toast, "error").mockReturnValue(1);
  const { hook, list } = await renderAudit("dashboard.cronAudit");
  await act(async () => hook.current.timeRange.onChange("custom", "invalid", ""));
  expect(error).toHaveBeenCalledWith("error", expect.anything());
  expect(list).toHaveBeenCalledTimes(1);
  expect(hook.current.logs).toEqual([1]);
  expect(hook.current.loading).toBe(false);
});

it("模型审计不读写分页，取消旧请求且忽略晚到的旧结果", async () => {
  const { hook, list, signals, storage } = await renderAudit("dashboard.auditModel", false);
  expect(list.mock.calls[0][0].pageSize).toBe(20);
  let resume!: () => void;
  list.mockImplementationOnce(async ({ page, pageSize }, signal) => {
    signals.push(signal);
    await new Promise<void>((resolve) => {
      resume = resolve;
    });
    return { logs: [page], pageInfo: { page, pageSize, total: 500 } };
  });
  await act(async () => {
    void hook.current.onPageChange(2, 20);
  });
  await act(async () => hook.current.onPageChange(3, 20));
  expect(signals[1].aborted).toBe(true);
  await act(async () => resume());
  expect(hook.current.logs).toEqual([3]);
  expect(hook.current.pageInfo.page).toBe(3);
  expect(storage.get("dashboard.auditModel.page")).toBe("4");
  expect(storage.get("dashboard.auditModel.pageSize")).toBe("50");
});
