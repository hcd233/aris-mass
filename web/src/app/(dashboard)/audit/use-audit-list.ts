"use client";

import { useEffect, useEffectEvent, useState } from "react";
import type { FacetDef, FilterBarQueryParams } from "@/components/filter-bar/types";
import { useFilterBar } from "@/components/filter-bar/use-filter-bar";
import type { TimeRangePickerProps } from "@/components/ui/time-range-picker";
import { usePaginatedList } from "@/hooks/use-paginated-list";
import type { AuditListParams } from "@/lib/api/audit-query";
import { computeRange } from "@/lib/time-range";
import type { PageInfo } from "@/lib/types";

type AuditRange = Pick<TimeRangePickerProps, "value" | "customStart" | "customEnd">;

interface AuditQuery {
  range: AuditRange;
  filters: FilterBarQueryParams;
}

function auditTimes({ value, customStart, customEnd }: AuditRange) {
  const { startTime, endTime } = computeRange(value, customStart, customEnd);
  return { startTime, endTime };
}

interface AuditListOptions<Log, Field extends string> {
  persistKey: string;
  persistPagination?: boolean;
  placeholder: string;
  errorTitle: string;
  facets: (Pick<FacetDef, "label" | "formatValue"> & { key: Field })[];
  loadOptions: (params: { field: Field; startTime: string; endTime: string }) => Promise<string[]>;
  list: (
    params: AuditListParams,
    signal: AbortSignal,
  ) => Promise<{ logs?: Log[]; pageInfo?: PageInfo }>;
}

export function useAuditList<Log, Field extends string>({
  persistKey,
  persistPagination = true,
  placeholder,
  errorTitle,
  facets: fields,
  loadOptions,
  list,
}: AuditListOptions<Log, Field>) {
  const [range, setRange] = useState<AuditRange>({ value: "24h", customStart: "", customEnd: "" });
  const facets = fields.map((field) => ({
    ...field,
    options: () => loadOptions({ field: field.key, ...auditTimes(range) }),
  }));
  const filterBar = useFilterBar({
    persistKey,
    facets,
    freeTextPlaceholder: placeholder,
    optionsCacheKey: `${range.value}:${range.customStart}:${range.customEnd}`,
  });
  const { queryParams } = filterBar;
  const {
    items: logs,
    pageInfo,
    loading,
    load,
  } = usePaginatedList({
    persistKey: persistPagination ? persistKey : undefined,
    errorTitle,
    fetchPage: async (page, pageSize, { range, filters }: AuditQuery, signal) => {
      const rsp = await list(
        {
          page,
          pageSize,
          query: filters.freeText || undefined,
          filter: filters.filter,
          sort: "desc",
          sortField: "created_at",
          ...auditTimes(range),
        },
        signal,
      );
      return { items: rsp.logs, pageInfo: rsp.pageInfo };
    },
  });

  const loadPage = (page: number, pageSize: number, nextRange = range) =>
    load(page, pageSize, { range: nextRange, filters: queryParams });

  // 首次和筛选变化回首页，翻页或修改每页条数不重复加载。
  const loadFirstPage = useEffectEvent(() => {
    void loadPage(1, pageInfo.pageSize);
  });
  useEffect(() => {
    loadFirstPage();
  }, [queryParams]);

  const onChange: TimeRangePickerProps["onChange"] = (value, customStart, customEnd) => {
    const next = { value, customStart, customEnd };
    setRange(next);
    void loadPage(1, pageInfo.pageSize, next);
  };

  return {
    logs,
    pageInfo,
    loading,
    onPageChange: loadPage,
    filterBar: { ...filterBar, facets, placeholder },
    timeRange: { ...range, onChange },
  };
}
