import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vitest";
import { useInfiniteList, type UseInfiniteListResult } from "./use-infinite-list";

it.each([{ firstPage: [] }, { firstPage: [1] }])(
  "consumes sparse pages once and retries the failed page (first page: $firstPage)",
  async ({ firstPage }) => {
    // The probe renders no DOM nodes. React only needs an event target for the root.
    const doc = Object.assign(new EventTarget(), { nodeType: 9, activeElement: null });
    const container = Object.assign(new EventTarget(), {
      nodeType: 1,
      nodeName: "DIV",
      tagName: "DIV",
      ownerDocument: doc,
    });
    vi.stubGlobal("window", { HTMLIFrameElement: class {} });
    vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
    vi.spyOn(console, "warn").mockImplementation(() => {});
    const root = createRoot(container as unknown as Element);
    const attempts: number[] = [];
    const fetcher = async (offset: number) => {
      attempts.push(offset);
      if (attempts.length === 2) throw new Error("offline");
      const pages = [firstPage, [], [5]];
      return { items: pages[Math.floor(offset / 2)], total: 5 };
    };
    let list!: UseInfiniteListResult<number>;
    function Probe() {
      list = useInfiniteList({ fetcher, pageSize: 2, enabled: true });
      return null;
    }
    try {
      await act(async () => {
        root.render(createElement(Probe));
      });
      expect(attempts).toEqual([0]);
      expect(list.items).toEqual(firstPage);
      await act(() => list.loadMore());
      expect(list.items).toEqual(firstPage);
      expect(list.failed).toBe(true);
      expect(list.hasMore).toBe(true);
      await act(() => list.loadMore());
      expect(attempts).toEqual([0, 2, 2]);
      expect(list.items).toEqual(firstPage);
      expect(list.lastPageEmpty).toBe(true);
      expect(list.failed).toBe(false);
      expect(list.hasMore).toBe(true);
      await act(() => list.loadMore());
      expect(list.items).toEqual([...firstPage, 5]);
      expect(list.lastPageEmpty).toBe(false);
      expect(list.failed).toBe(false);
      expect(list.hasMore).toBe(false);
      expect(attempts).toEqual([0, 2, 2, 4]);
    } finally {
      await act(() => root.unmount());
      vi.unstubAllGlobals();
      vi.restoreAllMocks();
    }
  },
);
