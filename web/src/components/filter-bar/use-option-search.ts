"use client";

import { useEffect, useState } from "react";
import type { SearchOption, SearchOptions } from "./types";

const firstPage = (source: SearchOptions | undefined, query: string) => ({
  source,
  query,
  page: 1,
  items: [] as SearchOption[],
  hasMore: false,
  loading: !!source,
  failed: false,
  attempt: 0,
});

/** 按需加载一页，搜索词改变立即隐藏旧候选。翻页失败保留已加载的项。 */
export function useOptionSearch(source: SearchOptions | undefined, query: string) {
  const [state, setState] = useState(() => firstPage(source, query));
  if (state.source !== source || state.query !== query) setState(firstPage(source, query));
  const { page, attempt } = state;
  useEffect(() => {
    if (!source) return;
    let active = true;
    const timer = setTimeout(
      async () => {
        try {
          const result = await source(query, page);
          if (!active) return;
          setState((prev) => {
            if (prev.source !== source || prev.query !== query || prev.attempt !== attempt)
              return prev;
            const byID = new Map(prev.items.map((o) => [o.value, o]));
            for (const item of result.items) byID.set(item.value, item);
            return {
              ...prev,
              items: [...byID.values()],
              hasMore: result.hasMore,
              loading: false,
              failed: false,
            };
          });
        } catch {
          if (active)
            setState((prev) =>
              prev.source === source && prev.query === query && prev.attempt === attempt
                ? { ...prev, loading: false, failed: true }
                : prev,
            );
        }
      },
      query && page === 1 ? 200 : 0,
    );
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [source, query, page, attempt]);
  return {
    ...state,
    advance: () =>
      setState((prev) => {
        if (prev.loading || (!prev.failed && !prev.hasMore)) return prev;
        return {
          ...prev,
          loading: true,
          failed: false,
          page: prev.failed ? prev.page : prev.page + 1,
          attempt: prev.attempt + 1,
        };
      }),
  };
}
