"use client";

import { TruncatedText } from "@/components/truncated-text";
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
import { useT } from "@/lib/i18n";
import type { DashboardHarnessItem } from "@/lib/types";
import { formatDecimal, formatInteger } from "@/lib/utils";
import { useDashboardQuery } from "@/components/dashboard/use-dashboard-query";
import { AnalysisPanel, type AnalysisRange } from "@/components/shared/record-tabs";
import { TooltipProvider } from "@/components/ui/tooltip";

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
        <EmptyDescription>{t("harness.evaluation.empty")}</EmptyDescription>
      </Empty>
    );
  }

  function rows(metrics: Metric[]) {
    return metrics.map(([field, render]) => (
      <TableRow key={field}>
        <th
          scope="row"
          className="sticky left-0 bg-card px-2 py-2 text-left font-normal text-muted-foreground"
        >
          <span className="block w-28 text-pretty @sm:w-44 @2xl:w-64">
            {t(`harness.evaluation.${field}`)}
          </span>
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
      <Table
        className="text-xs tabular-nums @2xl:text-sm"
        aria-label={t("harness.evaluation.title")}
      >
        <TableHeader>
          <TableRow>
            <TableHead scope="col" className="sticky left-0 bg-secondary">
              {t("harness.evaluation.activity")}
            </TableHead>
            {items.map((item) => (
              <TableHead key={item.name} scope="col" className="text-right">
                <TruncatedText className="ml-auto block min-w-20 max-w-36 @2xl:max-w-56">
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
              <span className="sticky left-0 px-2">{t("harness.evaluation.integrity")}</span>
            </th>
          </TableRow>
          {rows(integrity)}
        </TableBody>
      </Table>
      <div className="flex flex-col gap-1 text-xs leading-relaxed text-muted-foreground">
        <p>{t("harness.evaluation.hint")}</p>
        <p>{t("harness.evaluation.integrity_hint")}</p>
      </div>
    </div>
  );
}

export function HarnessEvaluation({ range }: { range: AnalysisRange }) {
  const t = useT();
  const query = useDashboardQuery(`${range.startTime}|${range.endTime}`, async (signal) => {
    const rsp = await api.fetchDashboardHarness(range, signal);
    if (!rsp.data) throw new Error("empty harness evaluation");
    return rsp.data.items;
  });
  return (
    <AnalysisPanel
      query={query}
      range={range}
      heading={<h2 className="text-sm font-medium">{t("harness.evaluation.by_client")}</h2>}
    >
      <TooltipProvider>
        <HarnessEvaluationTable items={query.data ?? []} />
      </TooltipProvider>
    </AnalysisPanel>
  );
}
