"use client";

import { useState } from "react";
import { useDashboardQuery } from "@/components/dashboard/use-dashboard-query";
import { SegmentedChoice } from "@/components/segmented-choice";
import { AnalysisPanel, type AnalysisRange } from "@/components/shared/record-tabs";
import { SortableHead } from "@/components/shared/sortable-head";
import { Badge } from "@/components/ui/badge";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api } from "@/lib/api-client";
import { formatRate } from "@/lib/dashboard";
import { formatCost } from "@/lib/money";
import { useT } from "@/lib/i18n";
import type {
  DashboardCacheGroup,
  DashboardCacheSavingsCurrency,
  DashboardCacheSavingsItem,
} from "@/lib/types";
import { cn, formatInteger } from "@/lib/utils";

export type CacheSortDirection = "asc" | "desc";

/** sortCacheSavings 按净节省排序（默认升序，负节省优先），同值按键保证稳定。 */
export function sortCacheSavings(
  items: DashboardCacheSavingsCurrency["groups"],
  direction: CacheSortDirection,
) {
  return [...items].sort((a, b) => {
    const diff = direction === "asc" ? a.netSavings - b.netSavings : b.netSavings - a.netSavings;
    return diff || a.key.localeCompare(b.key);
  });
}

function actualCost(item: DashboardCacheSavingsItem) {
  return item.inputCost + item.cacheReadCost + item.cacheWriteCost;
}

function signedCost(item: DashboardCacheSavingsItem, currency: string) {
  const formatted = formatCost(item.netSavings, currency);
  return item.netSavings > 0 ? `+${formatted}` : formatted;
}

function savingsTone(item: DashboardCacheSavingsItem) {
  if (!item.netSavings) return;
  return item.netSavings < 0 ? "text-destructive" : "text-positive";
}

export function CacheSavingsTable({
  currencies,
  groupBy,
}: {
  currencies: DashboardCacheSavingsCurrency[];
  groupBy: DashboardCacheGroup;
}) {
  const t = useT();
  const [direction, setDirection] = useState<CacheSortDirection>("asc");
  const visibleCurrencies = currencies.flatMap(({ currency, total, groups }) => {
    if (!currency || !total.comparable) return [];
    const rows = (groups ?? []).filter((item) => item.comparable > 0);
    return rows.length ? [{ currency, total, rows }] : [];
  });
  if (visibleCurrencies.length === 0) {
    return (
      <Empty>
        <EmptyDescription>{t("audit.cache_savings.empty")}</EmptyDescription>
      </Empty>
    );
  }
  return (
    <div className="flex flex-col gap-6">
      {visibleCurrencies.map(({ currency, total, rows }) => (
        <section key={currency} className="flex min-w-0 flex-col gap-4">
          <dl className="grid grid-cols-2 gap-x-4 gap-y-3 border-y py-4 tabular-nums @3xl:grid-cols-4">
            {[
              {
                label: t("audit.cache_savings.uncached"),
                value: formatCost(total.uncachedInputCost, currency),
              },
              {
                label: t("audit.cache_savings.actual"),
                value: formatCost(actualCost(total), currency),
              },
              {
                label: t("audit.cache_savings.net"),
                value: signedCost(total, currency),
                tone: savingsTone(total),
              },
              { label: t("audit.cache_savings.rate"), value: formatRate(total.savingsRate) },
            ].map(({ label, value, tone }) => (
              <div key={label} className="flex min-w-0 flex-col gap-1">
                <dt className="text-xs text-muted-foreground">{label}</dt>
                <dd
                  className={cn(
                    "font-display text-xl font-medium wrap-anywhere @3xl:text-2xl",
                    tone,
                  )}
                >
                  {value}
                </dd>
              </div>
            ))}
          </dl>
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <Badge variant="outline">{currency}</Badge>
            <span className="text-muted-foreground tabular-nums">
              {t("audit.cache_savings.coverage")} {formatRate(total.coverage)} (
              {formatInteger(total.comparable)}/{formatInteger(total.success)})
            </span>
          </div>
          <Table className="text-xs tabular-nums @2xl:text-sm">
            <TableHeader>
              <TableRow>
                <TableHead className="sticky left-0 bg-secondary">
                  {t(
                    groupBy === "model"
                      ? "audit.cache_savings.model"
                      : "audit.cache_savings.endpoint",
                  )}
                </TableHead>
                <SortableHead
                  label={t("audit.cache_savings.net")}
                  className="text-right"
                  field="savings"
                  sortField="savings"
                  sort={direction}
                  onSort={() => setDirection(direction === "asc" ? "desc" : "asc")}
                />
                <TableHead className="text-right">{t("audit.cache_savings.rate")}</TableHead>
                <TableHead className="text-right">{t("dashboard.kpi.cache_hit")}</TableHead>
                <TableHead className="text-right">{t("audit.cache_savings.uncached")}</TableHead>
                <TableHead className="text-right">{t("audit.cache_savings.actual")}</TableHead>
                <TableHead className="text-right">{t("audit.cache_savings.samples")}</TableHead>
                <TableHead className="text-right">{t("audit.cache_savings.coverage")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {sortCacheSavings(rows, direction).map((item) => (
                <TableRow key={item.key}>
                  <TableCell className="sticky left-0 min-w-24 max-w-32 bg-card whitespace-normal wrap-anywhere @2xl:max-w-64">
                    {item.name || item.key}
                  </TableCell>
                  <TableCell className={cn("text-right font-medium", savingsTone(item))}>
                    {signedCost(item, currency)}
                  </TableCell>
                  <TableCell className="text-right">{formatRate(item.savingsRate)}</TableCell>
                  <TableCell className="text-right">{formatRate(item.cacheHitRate)}</TableCell>
                  <TableCell className="text-right">
                    {formatCost(item.uncachedInputCost, currency)}
                  </TableCell>
                  <TableCell className="text-right">
                    {formatCost(actualCost(item), currency)}
                  </TableCell>
                  <TableCell className="text-right text-muted-foreground">
                    {formatInteger(item.comparable)}/{formatInteger(item.success)}
                  </TableCell>
                  <TableCell className="text-right">{formatRate(item.coverage)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      ))}
    </div>
  );
}

export function CacheSavingsPanel({ range }: { range: AnalysisRange }) {
  const t = useT();
  const [groupBy, setGroupBy] = useState<DashboardCacheGroup>("model");
  const query = useDashboardQuery(
    `${range.startTime}|${range.endTime}|${groupBy}`,
    async (signal) => {
      const rsp = await api.fetchDashboardCacheSavings({ ...range, groupBy }, signal);
      return rsp.data ?? [];
    },
  );

  return (
    <AnalysisPanel
      query={query}
      range={range}
      heading={
        <SegmentedChoice<DashboardCacheGroup>
          size="sm"
          label={t("audit.cache_savings.group_by")}
          value={groupBy}
          onValueChange={setGroupBy}
          options={[
            { value: "model", label: t("audit.cache_savings.group.model") },
            { value: "endpoint", label: t("audit.cache_savings.group.endpoint") },
          ]}
        />
      }
    >
      <CacheSavingsTable currencies={query.data ?? []} groupBy={groupBy} />
      <p className="text-xs leading-relaxed text-muted-foreground">
        {t("audit.cache_savings.hint")}
      </p>
    </AnalysisPanel>
  );
}
