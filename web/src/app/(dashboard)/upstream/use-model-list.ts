import { useEffect, useEffectEvent, useRef } from "react";
import { usePaginatedList, type LoadOptions } from "@/hooks/use-paginated-list";
import { usePersistentState } from "@/hooks/use-persistent-state";
import { api } from "@/lib/api-client";
import { useT } from "@/lib/i18n";
import type { ModelListSortField } from "@/lib/types";
import {
  DEFAULT_MODEL_SORT_DIR,
  DEFAULT_MODEL_SORT_FIELD,
  buildModelListParams,
  nextSortState,
} from "./model-list-params";

const PERSIST_KEY = "dashboard.upstream.flat";

/** 平铺视图按模型分页，与分组视图各自保留页码和查询条件。 */
export function useModelList(opts: {
  freeText: string;
  params: Record<string, string>;
  enabled: boolean;
}) {
  const t = useT();
  const { freeText, params, enabled } = opts;
  const [sortField, setSortField] = usePersistentState<ModelListSortField>(
    `${PERSIST_KEY}.sortField`,
    DEFAULT_MODEL_SORT_FIELD,
  );
  const [sort, setSort] = usePersistentState<"asc" | "desc">(
    `${PERSIST_KEY}.sort`,
    DEFAULT_MODEL_SORT_DIR,
  );
  const query = { freeText, params, sortField, sort };
  const { items, pageInfo, loading, load, reload, cancel } = usePaginatedList({
    persistKey: PERSIST_KEY,
    persistOnRequest: true,
    defaultPageSize: 10,
    errorTitle: t("upstream.load_error"),
    fetchPage: (page, pageSize, filters: typeof query, signal) =>
      api.listModelsPage(buildModelListParams({ page, pageSize, ...filters }), signal),
  });

  // 初次激活和切回保留目标页码，只有筛选或排序实际变化时回首页。
  const signature = JSON.stringify(query);
  const previous = useRef(signature);
  const loadQuery = useEffectEvent(() => {
    void load(previous.current === signature ? undefined : 1, undefined, query);
    previous.current = signature;
  });
  useEffect(() => {
    if (!enabled) return;
    loadQuery();
    return cancel;
  }, [enabled, signature, cancel]);

  const toggleSort = (field: ModelListSortField) => {
    const next = nextSortState({ sortField, sort }, field);
    setSortField(next.sortField);
    setSort(next.sort);
  };

  return {
    items,
    pageInfo,
    loading,
    sortField,
    sort,
    toggleSort,
    refresh: (page?: number, pageSize?: number, options?: LoadOptions) =>
      reload(page, pageSize, options),
  };
}
