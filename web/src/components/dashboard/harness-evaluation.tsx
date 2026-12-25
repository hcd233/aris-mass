"use client";

import { useState } from "react";
import { ArrowUpRight, ListChecks } from "lucide-react";
import { TruncatedText } from "@/components/truncated-text";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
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
import { useT } from "@/lib/i18n";
import type { DashboardHarnessItem } from "@/lib/types";
import { formatDateTime, formatDecimal, formatInteger } from "@/lib/utils";
import { useDashboardQuery } from "./use-dashboard-query";
import type { DashboardRange } from "./use-dashboard-range";

type WindowRange = Pick<DashboardRange, "startTime" | "endTime">;
type Metric = [string, (item: DashboardHarnessItem) => string];

const activity: Metric[] = [
  ["sessions", (r) => formatInteger(r.sessions)],
  ["tool_sessions", (r) => formatInteger(r.toolSessions)],
  ["segments", (r) => formatInteger(r.segments)],
  ["tool_segments", (r) => formatInteger(r.toolSegments)],
  ["calls", (r) => formatInteger(r.toolCalls)],
  ["batches", (r) => formatInteger(r.batches)],
  ["calls_per_segment", (r) => (r.segments ? formatDecimal(r.toolCalls / r.segments) : "—")],
  ["batches_per_segment", (r) => (r.segments ? formatDecimal(r.batches / r.segments) : "—")],
  ["distribution", (r) => `${formatInteger(r.p50)} / ${formatInteger(r.p90)}`],
  ["multi", (r) => formatRate(r.batches ? r.multiCallBatches / r.batches : null, 2)],
  ["repeats", (r) => formatInteger(r.consecutiveRepeats)],
];
const integrity: Metric[] = [
  ["count_mismatch", (r) => formatInteger(r.countMismatchBatches)],
  ["id_mismatch", (r) => formatInteger(r.idMismatchBatches)],
];

export function HarnessEvaluationTable({ items }: { items: DashboardHarnessItem[] }) {
  const t = useT();
  if (!items.length) {
    return (
      <Empty>
        <EmptyDescription>{t("dashboard.evaluation.empty")}</EmptyDescription>
      </Empty>
    );
  }

  function rows(metrics: Metric[]) {
    return metrics.map(([field, render]) => (
      <TableRow key={field}>
        <th
          scope="row"
          className="sticky left-0 bg-popover px-2 py-1.5 text-left font-normal text-muted-foreground"
        >
          {t(`dashboard.evaluation.${field}`)}
        </th>
        {items.map((item) => (
          <TableCell key={item.name} className="py-1.5 text-right">
            {render(item)}
          </TableCell>
        ))}
      </TableRow>
    ));
  }

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <Table className="text-xs tabular-nums" aria-label={t("dashboard.evaluation.title")}>
        <TableHeader>
          <TableRow>
            <TableHead scope="col" className="sticky left-0 bg-popover">
              {t("dashboard.evaluation.activity")}
            </TableHead>
            {items.map((item) => (
              <TableHead key={item.name} scope="col" className="text-right">
                <TruncatedText className="ml-auto block min-w-20 max-w-36">
                  {item.name}
                </TruncatedText>
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>{rows(activity)}</TableBody>
        <TableBody>
          <TableRow className="bg-muted/50">
            <th scope="rowgroup" colSpan={items.length + 1} className="py-2 text-left font-medium">
              <span className="sticky left-0 px-2">{t("dashboard.evaluation.integrity")}</span>
            </th>
          </TableRow>
          {rows(integrity)}
        </TableBody>
      </Table>
      <p className="text-xs leading-relaxed text-muted-foreground">
        {t("dashboard.evaluation.integrity_hint")}
      </p>
    </div>
  );
}

function HarnessResults({ windowRange }: { windowRange: WindowRange }) {
  const t = useT();
  const { data, loading, error, retry } = useDashboardQuery(
    `${windowRange.startTime}|${windowRange.endTime}`,
    async (signal) => {
      const rsp = await api.fetchDashboardHarness(windowRange, signal);
      if (!rsp.data) throw new Error("empty harness evaluation");
      return rsp.data.items;
    },
  );
  if (loading)
    return <Skeleton role="status" aria-label={t("common.loading")} className="h-40 w-full" />;
  if (error) {
    return (
      <div className="flex flex-col items-center gap-2 py-6 text-xs">
        <span role="alert">{t("charts.failed_to_load")}</span>
        <Button size="sm" variant="outline" onClick={retry}>
          {t("charts.retry")}
        </Button>
      </div>
    );
  }
  return <HarnessEvaluationTable items={data ?? []} />;
}

/** 打开时固定查询窗口，避免仪表盘自动刷新重复扫描消息。关闭时卸载查询并中止在途请求。 */
export function HarnessEvaluation({ range }: { range: WindowRange }) {
  const t = useT();
  const [snapshot, setSnapshot] = useState<WindowRange | null>(null);
  return (
    <Dialog
      open={snapshot !== null}
      onOpenChange={(open) =>
        setSnapshot(open ? { startTime: range.startTime, endTime: range.endTime } : null)
      }
    >
      <DialogTrigger
        render={
          <Button size="xs" variant="outline" className="w-full justify-between">
            <span className="inline-flex items-center gap-1.5">
              <ListChecks data-icon="inline-start" aria-hidden />
              {t("dashboard.evaluation.open")}
            </span>
            <ArrowUpRight data-icon="inline-end" aria-hidden />
          </Button>
        }
      />
      <DialogContent className="grid-cols-[minmax(0,1fr)] sm:max-w-3xl">
        <DialogHeader className="pr-6">
          <DialogTitle>{t("dashboard.evaluation.title")}</DialogTitle>
          {snapshot && (
            <DialogDescription className="text-xs tabular-nums">
              {formatDateTime(snapshot.startTime)} – {formatDateTime(snapshot.endTime)}
            </DialogDescription>
          )}
        </DialogHeader>
        <p className="text-xs leading-relaxed text-muted-foreground">
          {t("dashboard.evaluation.hint")}
        </p>
        {snapshot && <HarnessResults windowRange={snapshot} />}
      </DialogContent>
    </Dialog>
  );
}
