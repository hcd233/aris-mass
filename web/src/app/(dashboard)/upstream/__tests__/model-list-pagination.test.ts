import { act } from "react";
import { beforeEach, expect, it, onTestFinished, vi } from "vitest";
import { usePaginatedList } from "@/hooks/use-paginated-list";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import type { ListModelsPageRsp } from "@/lib/types";
import { renderHook, stubLocalStorage } from "../../../../../test/render-hook";
import { useModelList } from "../use-model-list";
import { model } from "./model-fixture";

vi.mock("@/lib/api-client", () => ({ api: { listModelsPage: vi.fn() } }));
vi.mock("@/lib/api-error-handler", () => ({ showErrorToast: vi.fn() }));
vi.mock("@/lib/i18n", () => {
  const t = (key: string) => key;
  return { useT: () => t };
});

const list = vi.mocked(api.listModelsPage);
const page = (page: number, pageSize: number): ListModelsPageRsp => ({
  error: null,
  pageInfo: { page, pageSize, total: 50 },
  items: [{ ...model, id: page }],
});

beforeEach(() => {
  vi.clearAllMocks();
  list.mockImplementation(async (p) => page(p.page, p.pageSize));
});

it("仅活动时加载，恢复平铺页码，翻页、切回、刷新和换排序各只请求一次", async () => {
  const storage = stubLocalStorage();
  storage.set("dashboard.upstream.page", "5");
  storage.set("dashboard.upstream.flat.page", "3");
  const options = { enabled: false, freeText: "", params: {} };
  const hook = await renderHook(() => useModelList(options));
  expect(list).not.toHaveBeenCalled();
  options.enabled = true;
  await hook.rerender();
  await act(async () => hook.current.refresh(2, 20));
  expect(storage.get("dashboard.upstream.flat.pageSize")).toBe("20");
  expect(storage.get("dashboard.upstream.flat.page")).toBe("2");
  expect(storage.get("dashboard.upstream.page")).toBe("5");
  options.enabled = false;
  await hook.rerender();
  options.enabled = true;
  await hook.rerender();
  await act(async () => hook.current.refresh());
  await act(async () => hook.current.toggleSort("alias"));
  expect(list.mock.calls.map(([p]) => [p.page, p.pageSize, p.sortField, p.sort])).toEqual([
    [3, 10, "created_at", "desc"],
    [2, 20, "created_at", "desc"],
    [2, 20, "created_at", "desc"],
    [2, 20, "created_at", "desc"],
    [1, 20, "alias", "asc"],
  ]);
  expect(storage.get("dashboard.upstream.flat.sortField")).toBe('"alias"');
});

it("换筛选回首页，迟到的刷新只查询当前条件，不覆盖上次成功结果", async () => {
  stubLocalStorage();
  const options = { enabled: true, freeText: "", params: {} };
  const hook = await renderHook(() => useModelList(options));
  await act(async () => hook.current.refresh(2, 10));
  const refresh = hook.current.refresh;
  options.freeText = "chat";
  options.params = { status: "disabled" };
  await hook.rerender();
  list.mockRejectedValueOnce(new Error("offline"));
  await act(async () => refresh());
  expect(list.mock.calls.map(([p]) => [p.page, p.query, p.status])).toEqual([
    [1, undefined, undefined],
    [2, undefined, undefined],
    [1, "chat", "disabled"],
    [1, "chat", "disabled"],
  ]);
  expect(hook.current.items[0].id).toBe(1);
  expect(hook.current.loading).toBe(false);
  expect(showErrorToast).toHaveBeenCalledTimes(1);
});

it.each(["继续平铺", "切走再切回"])("筛选首页在途时%s，刷新不能恢复旧的第 3 页", async (path) => {
  const storage = stubLocalStorage();
  storage.set("dashboard.upstream.flat.page", "3");
  const options = { enabled: true, freeText: "", params: {} };
  const hook = await renderHook(() => useModelList(options));
  const refresh = hook.current.refresh;
  const pending = Promise.withResolvers<ListModelsPageRsp>();
  list.mockReturnValueOnce(pending.promise);
  options.freeText = "changed";
  await hook.rerender();
  expect(storage.get("dashboard.upstream.flat.page")).toBe("1");
  if (path === "继续平铺") {
    await act(async () => {
      refresh();
    });
  } else {
    options.enabled = false;
    await hook.rerender();
    options.enabled = true;
    await hook.rerender();
  }
  expect(list.mock.calls.map(([p]) => [p.page, p.query])).toEqual([
    [3, undefined],
    [1, "changed"],
    [1, "changed"],
  ]);
  await act(async () => pending.resolve(page(1, 10)));
  expect(storage.get("dashboard.upstream.flat.page")).toBe("1");
});

it("翻页在途时刷新沿用目标页和每页条数，迟到的响应不能覆盖结果", async () => {
  const storage = stubLocalStorage();
  const options = { enabled: true, freeText: "", params: {} };
  const hook = await renderHook(() => useModelList(options));
  const refresh = hook.current.refresh;
  const pending = Promise.withResolvers<ListModelsPageRsp>();
  list.mockReturnValueOnce(pending.promise);
  await act(async () => {
    refresh(2, 20);
  });
  expect(storage.get("dashboard.upstream.flat.page")).toBe("2");
  expect(storage.get("dashboard.upstream.flat.pageSize")).toBe("20");
  await act(async () => {
    refresh();
  });
  await act(async () => pending.resolve(page(1, 10)));
  expect(list.mock.calls.map(([p]) => [p.page, p.pageSize])).toEqual([
    [1, 10],
    [2, 20],
    [2, 20],
  ]);
  expect(hook.current.pageInfo).toMatchObject({ page: 2, pageSize: 20 });
});

it("排序失败仍显示上次成功数据，卸载后新排序从首页恢复", async () => {
  const storage = stubLocalStorage();
  storage.set("dashboard.upstream.flat.page", "3");
  onTestFinished(() => {
    expect(storage.get("dashboard.upstream.flat.sortField")).toBe('"alias"');
    expect(storage.get("dashboard.upstream.flat.page")).toBe("1");
  });
  const hook = await renderHook(() => useModelList({ enabled: true, freeText: "", params: {} }));
  list.mockRejectedValueOnce(new Error("offline"));
  await act(async () => hook.current.toggleSort("alias"));
  expect(hook.current.pageInfo.page).toBe(3);
  expect(hook.current.items[0].id).toBe(3);
  expect(hook.current.loading).toBe(false);
});

it("其他分页列表默认仅在请求成功后保存页码", async () => {
  const storage = stubLocalStorage();
  const pending = Promise.withResolvers<ListModelsPageRsp>();
  const hook = await renderHook(() =>
    usePaginatedList({ persistKey: "other", fetchPage: () => pending.promise }),
  );
  await act(async () => {
    void hook.current.load(2, 20, undefined);
  });
  expect(storage.has("other.page")).toBe(false);
  await act(async () => pending.resolve(page(2, 20)));
  expect(storage.get("other.page")).toBe("2");
});

it("卸载后旧的保存回调不再刷新列表", async () => {
  stubLocalStorage();
  // Vitest 反序清理，renderHook 先卸载。旧页面的回调在新页面环境中完成。
  onTestFinished(async () => {
    vi.stubGlobal("window", {});
    try {
      const next = stubLocalStorage();
      next.set("dashboard.upstream.flat.page", "5");
      await refresh();
      expect(list).toHaveBeenCalledTimes(1);
      expect(next.get("dashboard.upstream.flat.page")).toBe("5");
    } finally {
      vi.unstubAllGlobals();
    }
  });
  const hook = await renderHook(() => useModelList({ enabled: true, freeText: "", params: {} }));
  const refresh = hook.current.refresh;
});

it("持久化页码越界时重取末页并更新存储", async () => {
  const storage = stubLocalStorage();
  storage.set("dashboard.upstream.flat.page", "9");
  list.mockResolvedValueOnce({ ...page(9, 10), items: [] });
  const params = {};
  const hook = await renderHook(() => useModelList({ enabled: true, freeText: "", params }));
  expect(list.mock.calls.map(([p]) => p.page)).toEqual([9, 5]);
  expect(hook.current.pageInfo.page).toBe(5);
  expect(storage.get("dashboard.upstream.flat.page")).toBe("5");
  await act(async () => {
    hook.current.refresh();
  });
  expect(list.mock.calls.map(([p]) => p.page)).toEqual([9, 5, 5]);
});

it.each(["响应", "错误"])("切回分组后取消请求并丢弃迟到的%s", async (outcome) => {
  const storage = stubLocalStorage();
  const options = { enabled: true, freeText: "", params: {} };
  const hook = await renderHook(() => useModelList(options));
  const pending = Promise.withResolvers<ListModelsPageRsp>();
  list.mockReturnValueOnce(pending.promise);
  const refresh = hook.current.refresh;
  await act(async () => {
    refresh(2, 10);
  });
  const signal = list.mock.lastCall![1];
  options.enabled = false;
  await hook.rerender();
  expect(signal?.aborted).toBe(true);
  expect(hook.current.loading).toBe(false);
  await act(async () => {
    if (outcome === "响应") pending.resolve(page(4, 10));
    else pending.reject(new Error("offline"));
    refresh(3, 10);
  });
  expect(list).toHaveBeenCalledTimes(2);
  expect(showErrorToast).not.toHaveBeenCalled();
  expect(storage.get("dashboard.upstream.flat.page")).toBe("2");
  expect(hook.current.items[0].id).toBe(1);
});
