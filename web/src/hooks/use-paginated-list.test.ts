import { act } from "react";
import { expect, it, vi } from "vitest";
import { renderHook } from "../../test/render-hook";
import { usePaginatedList } from "./use-paginated-list";
import { useOptimisticUpdate } from "./use-optimistic-update";

it.each([
  [true, false],
  [false, false],
  [true, true],
  [false, true],
])("删除后旧快照不能覆盖其他行的乐观写（写成功：%s，写先发：%s）", async (success, writeFirst) => {
  const rows = [
    { id: 1, value: 10, hits: 0 },
    { id: 2, value: 20, hits: 0 },
  ];
  const pending = Promise.withResolvers<{ items: typeof rows }>();
  const write = Promise.withResolvers<void>();
  const fetchPage = vi
    .fn()
    .mockResolvedValueOnce({ items: rows })
    .mockReturnValueOnce(pending.promise);
  const list = await renderHook(() => {
    const page = usePaginatedList<(typeof rows)[number]>({ fetchPage });
    const change = useOptimisticUpdate({
      setItems: page.setItems,
      getKey: (row) => row.id,
      update: () => write.promise,
    });
    return { ...page, change };
  });
  await act(async () => {
    await list.current.load(1, 10, undefined);
  });
  const update = () => act(() => list.current.change.apply(rows[1], { value: 21 }));
  if (writeFirst) await update();
  await act(async () => {
    void list.current.reload(undefined, undefined, { silent: true });
  });
  if (!writeFirst) await update();
  expect(list.current.loading).toBe(false);
  expect(list.current.items[1].value).toBe(21);
  if (success) await act(async () => write.resolve());
  await act(async () => pending.resolve({ items: [{ ...rows[1], hits: 5 }] }));
  expect(list.current.items).toEqual([{ id: 2, value: 21, hits: 5 }]);
  if (!success) {
    await act(async () => write.reject(new Error("failed")));
    expect(list.current.items).toEqual([{ id: 2, value: 20, hits: 5 }]);
  }
});

it("reload silent 不切 loading，刷新在途时保留旧列表", async () => {
  const first = Promise.withResolvers<{
    items: number[];
    pageInfo: { page: number; pageSize: number; total: number };
  }>();
  const second = Promise.withResolvers<{
    items: number[];
    pageInfo: { page: number; pageSize: number; total: number };
  }>();
  const fetchPage = vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
  const list = await renderHook(() => usePaginatedList({ fetchPage }));

  await act(async () => {
    void list.current.load(1, 10, undefined);
  });
  await act(async () =>
    first.resolve({ items: [1, 2], pageInfo: { page: 1, pageSize: 10, total: 2 } }),
  );
  expect(list.current.loading).toBe(false);
  expect(list.current.items).toEqual([1, 2]);

  let reloaded: ReturnType<typeof list.current.reload> | undefined;
  await act(async () => {
    reloaded = list.current.reload(undefined, undefined, { silent: true });
  });
  expect(list.current.loading).toBe(false);
  expect(list.current.items).toEqual([1, 2]);

  await act(async () =>
    second.resolve({ items: [1], pageInfo: { page: 1, pageSize: 10, total: 1 } }),
  );
  await reloaded;
  expect(list.current.items).toEqual([1]);
  expect(list.current.loading).toBe(false);
});
