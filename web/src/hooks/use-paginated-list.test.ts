import { act } from "react";
import { expect, it, vi } from "vitest";
import { renderHook } from "../../test/render-hook";
import { usePaginatedList } from "./use-paginated-list";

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
