import { act } from "react";
import { expect, it, onTestFinished, vi } from "vitest";
import { renderHook } from "../../test/render-hook";
import { useInfiniteList } from "./use-infinite-list";

it("首屏加载期间哨兵已触发，延时失败后仍能在原偏移手动重试", async () => {
  const pending = Promise.withResolvers<{ items: number[]; total: number }>();
  const fetcher = vi
    .fn()
    .mockReturnValueOnce(pending.promise)
    .mockResolvedValueOnce({ items: [1], total: 1 });
  const list = await renderHook(() =>
    useInfiniteList<number>({ fetcher, pageSize: 20, enabled: true }),
  );
  await act(() => list.current.loadMore());
  expect(fetcher).toHaveBeenCalledTimes(1);
  await act(async () => {
    pending.reject(new Error("offline"));
  });
  expect(list.current.failed).toBe(true);
  expect(list.current.loading).toBe(false);
  expect(fetcher).toHaveBeenCalledTimes(1);
  await act(() => list.current.loadMore());
  expect(fetcher.mock.calls.map(([offset]) => offset)).toEqual([0, 0]);
  expect(list.current.items).toEqual([1]);
  expect(list.current.failed).toBe(false);
  expect(list.current.hasMore).toBe(false);
});

it.each([{ firstPage: [] }, { firstPage: [1] }])(
  "consumes sparse pages once and retries the failed page (first page: $firstPage)",
  async ({ firstPage }) => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    onTestFinished(() => {
      warn.mockRestore();
    });
    const attempts: number[] = [];
    const fetcher = async (offset: number) => {
      attempts.push(offset);
      if (attempts.length === 2) throw new Error("offline");
      const pages = [firstPage, [], [5]];
      return { items: pages[Math.floor(offset / 2)], total: 5 };
    };
    const list = await renderHook(() => useInfiniteList({ fetcher, pageSize: 2, enabled: true }));
    expect(attempts).toEqual([0]);
    expect(list.current.items).toEqual(firstPage);
    await act(() => list.current.loadMore());
    expect(list.current.items).toEqual(firstPage);
    expect(list.current.failed).toBe(true);
    expect(list.current.hasMore).toBe(true);
    await act(() => list.current.loadMore());
    expect(attempts).toEqual([0, 2, 2]);
    expect(list.current.items).toEqual(firstPage);
    expect(list.current.lastPageEmpty).toBe(true);
    expect(list.current.failed).toBe(false);
    expect(list.current.hasMore).toBe(true);
    await act(() => list.current.loadMore());
    expect(list.current.items).toEqual([...firstPage, 5]);
    expect(list.current.lastPageEmpty).toBe(false);
    expect(list.current.failed).toBe(false);
    expect(list.current.hasMore).toBe(false);
    expect(attempts).toEqual([0, 2, 2, 4]);
  },
);
