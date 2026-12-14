"use client";

import { useState } from "react";
import { ArrowDownWideNarrow, ArrowRight, ArrowUpWideNarrow, Wallet } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { dashboardApi } from "@/lib/api/dashboard";
import { formatCostShort, formatRate } from "@/lib/dashboard";
import { useT } from "@/lib/i18n";

import { useDashboardQuery } from "./use-dashboard-query";
import type { DashboardRange } from "./use-dashboard-range";
import type { DashboardCacheGroup, DashboardCacheSavingsCurrency } from "@/lib/types";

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

function signedCost(value: number, currency?: string) {
  const formatted = formatCostShort(value, currency);
  return value > 0 ? `+${formatted}` : formatted;
}

/** CacheSavingsTable 纯展示：净节省可负，零基准与无样本显示「—」。 */
export function CacheSavingsTable({ currencies }: { currencies: DashboardCacheSavingsCurrency[] }) {
  const t = useT();
  if (currencies.length === 0) {
    return (
      <p className="py-6 text-center text-xs text-muted-foreground">
        {t("dashboard.cache_savings.empty")}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-4">
      {currencies.map((group) => (
        <section key={group.currency || "none"} className="flex flex-col gap-1.5">
          <header className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="font-medium">
              {group.currency || t("dashboard.cache_savings.unpriced")}
            </span>
            <span className="flex flex-wrap items-center gap-x-3 text-muted-foreground tabular-nums">
              <span>
                {t("dashboard.cache_savings.uncached")}{" "}
                {formatCostShort(group.total.uncachedInputCost, group.currency)}
              </span>
              <span className={group.total.netSavings < 0 ? "text-destructive" : "text-positive"}>
                {t("dashboard.cache_savings.net")}{" "}
                {signedCost(group.total.netSavings, group.currency)}
              </span>
              <span>{formatRate(group.total.savingsRate)}</span>
              <Badge variant="outline">
                {t("dashboard.cache_savings.coverage")} {formatRate(group.total.coverage, 0)}
              </Badge>
            </span>
          </header>
          <Table className="text-xs tabular-nums">
            <TableHeader>
              <TableRow className="text-left text-muted-foreground">
                <TableHead className="py-1 font-normal">
                  {t("dashboard.cache_savings.name")}
                </TableHead>
                <TableHead className="py-1 text-right font-normal">
                  {t("dashboard.cache_savings.samples")}
                </TableHead>
                <TableHead className="py-1 text-right font-normal">
                  {t("dashboard.cache_savings.net")}
                </TableHead>
                <TableHead className="py-1 text-right font-normal">
                  {t("dashboard.cache_savings.rate")}
                </TableHead>
                <TableHead className="py-1 text-right font-normal">
                  {t("dashboard.cache_savings.coverage")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {group.groups.map((item) => (
                <TableRow key={item.key}>
                  <TableCell className="max-w-[16rem] py-1 whitespace-normal [overflow-wrap:anywhere]">
                    {item.name || item.key}
                  </TableCell>
                  <TableCell className="py-1 text-right text-muted-foreground">
                    {item.comparable}/{item.success}
                  </TableCell>
                  <TableCell
                    className={`py-1 text-right ${item.netSavings < 0 ? "text-destructive" : ""}`}
                  >
                    {signedCost(item.netSavings, group.currency)}
                  </TableCell>
                  <TableCell className="py-1 text-right">{formatRate(item.savingsRate)}</TableCell>
                  <TableCell className="py-1 text-right">{formatRate(item.coverage, 0)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </section>
      ))}
    </div>
  );
}

function CacheSavingsBody({ range }: { range: DashboardRange }) {
  const t = useT();
  const [groupBy, setGroupBy] = useState<DashboardCacheGroup>("model");
  const [direction, setDirection] = useState<CacheSortDirection>("asc");

  const { data, loading, error, retry } = useDashboardQuery(
    `${range.startTime}|${range.endTime}|${groupBy}`,
    async (signal) => {
      const rsp = await dashboardApi.fetchDashboardCacheSavings(
        { startTime: range.startTime, endTime: range.endTime, groupBy },
        signal,
      );
      return rsp.data ?? [];
    },
  );

  const currencies = (data ?? []).map((group) => ({
    ...group,
    groups: sortCacheSavings(group.groups ?? [], direction),
  }));

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex gap-1">
          {(["model", "endpoint"] as const).map((value) => (
            <Button
              key={value}
              size="xs"
              variant={groupBy === value ? "secondary" : "ghost"}
              onClick={() => setGroupBy(value)}
            >
              {t(`dashboard.cache_savings.group.${value}`)}
            </Button>
          ))}
        </div>
        <Button
          size="xs"
          variant="ghost"
          onClick={() => setDirection((d) => (d === "asc" ? "desc" : "asc"))}
        >
          {direction === "asc" ? <ArrowDownWideNarrow /> : <ArrowUpWideNarrow />}
          {t("dashboard.cache_savings.sort_net")}
        </Button>
      </div>
      {loading && !data ? (
        <Skeleton className="h-40 w-full" />
      ) : error && !data ? (
        <div className="flex flex-col items-center gap-2 py-6 text-xs text-muted-foreground">
          <span>{t("charts.failed_to_load")}</span>
          <Button variant="outline" size="xs" onClick={retry}>
            {t("charts.retry")}
          </Button>
        </div>
      ) : (
        <CacheSavingsTable currencies={currencies} />
      )}
      <p className="text-[11px] text-muted-foreground">{t("dashboard.cache_savings.hint")}</p>
    </div>
  );
}

/** CacheSavingsDialog 命中率旁的缓存成本入口；首次打开才发起查询。 */
export function CacheSavingsDialog({ range }: { range: DashboardRange }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger
        render={
          <Button
            variant="outline"
            size="xs"
            className="w-full justify-between gap-2 border-border bg-secondary/60 px-2 font-medium text-primary-ink hover:border-primary/40 hover:bg-secondary"
          >
            <span className="flex min-w-0 items-center gap-1.5">
              <Wallet aria-hidden="true" className="size-3.5" />
              {t("dashboard.cache_savings.cta")}
            </span>
            <ArrowRight
              aria-hidden="true"
              className="size-3.5 transition-transform duration-150 group-hover/button:translate-x-0.5"
            />
          </Button>
        }
      />
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t("dashboard.cache_savings.title")}</DialogTitle>
        </DialogHeader>
        {open && <CacheSavingsBody range={range} />}
      </DialogContent>
    </Dialog>
  );
}
