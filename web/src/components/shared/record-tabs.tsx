"use client";

import { useState, type ReactNode } from "react";
import type { DashboardQuery } from "@/components/dashboard/use-dashboard-query";
import { RequestTrace } from "@/components/request-trace";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useT } from "@/lib/i18n";
import { formatDateTime } from "@/lib/utils";
import { LocaleStableText } from "@/components/locale-stable-text";
import { CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { TimeRangePicker, type TimeRangePickerProps } from "@/components/ui/time-range-picker";
import { computeRange, type TimeRangeKey } from "@/lib/time-range";

export type AnalysisRange = { startTime: string; endTime: string };

function snapshot(value: TimeRangeKey, customStart: string, customEnd: string) {
  const { startTime, endTime } = computeRange(value, customStart, customEnd);
  return { value, customStart, customEnd, range: { startTime, endTime } };
}

export function RecordTabs({
  label,
  recordsLabel,
  analysisLabel,
  timeRange,
  analysis,
  children,
}: {
  label: string;
  recordsLabel: string;
  analysisLabel: string;
  timeRange?: TimeRangePickerProps;
  analysis: (range: AnalysisRange) => ReactNode;
  children: ReactNode;
}) {
  const [showAnalysis, setShowAnalysis] = useState(!children);
  const [period, setPeriod] = useState(() => snapshot("7d", "", ""));

  // 打开时固定统计区间。只有审计列表共享时间筛选，返回时才同步。
  function switchTab(next: unknown) {
    if (next === "analysis") {
      const { value, customStart, customEnd } = timeRange ?? period;
      setPeriod(snapshot(value, customStart, customEnd));
    } else if (
      timeRange &&
      (period.value !== timeRange.value ||
        period.customStart !== timeRange.customStart ||
        period.customEnd !== timeRange.customEnd)
    ) {
      timeRange.onChange(period.value, period.customStart, period.customEnd);
    }
    setShowAnalysis(next === "analysis");
  }

  const picker = showAnalysis ? (
    <TimeRangePicker
      value={period.value}
      customStart={period.customStart}
      customEnd={period.customEnd}
      onChange={(...args) => setPeriod(snapshot(...args))}
    />
  ) : timeRange ? (
    <TimeRangePicker {...timeRange} />
  ) : null;

  if (!children) {
    return (
      <>
        <CardHeader className="@container/filters flex flex-wrap items-center justify-between gap-3">
          <CardTitle>{analysisLabel}</CardTitle>
          {picker}
        </CardHeader>
        <CardContent className="@container">{analysis(period.range)}</CardContent>
      </>
    );
  }

  return (
    <Tabs
      value={showAnalysis ? "analysis" : "records"}
      onValueChange={switchTab}
      className="min-w-0 gap-4"
    >
      <CardHeader className="@container/filters flex flex-wrap items-center justify-between gap-x-5 gap-y-3">
        <TabsList variant="line" aria-label={label} className="max-w-full gap-4 p-0">
          <TabsTrigger
            value="records"
            className="flex-none px-0 text-xs after:bg-primary @sm/filters:text-sm"
          >
            <LocaleStableText text={recordsLabel} />
          </TabsTrigger>
          <TabsTrigger
            value="analysis"
            className="flex-none px-0 text-xs after:bg-primary @sm/filters:text-sm"
          >
            <LocaleStableText text={analysisLabel} />
          </TabsTrigger>
        </TabsList>
        {picker}
      </CardHeader>
      <CardContent className="@container">
        <TabsContent value="records" keepMounted>
          {children}
        </TabsContent>
        <TabsContent value="analysis">{showAnalysis && analysis(period.range)}</TabsContent>
      </CardContent>
    </Tabs>
  );
}

export function AnalysisPanel({
  range,
  heading,
  query,
  children,
}: {
  range: AnalysisRange;
  heading: ReactNode;
  query: Pick<DashboardQuery<unknown>, "loading" | "error" | "retry" | "traceId">;
  children: ReactNode;
}) {
  const t = useT();
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        {heading}
        <p className="text-[11px] text-muted-foreground tabular-nums @xs:text-xs">
          <time dateTime={range.startTime} className="whitespace-nowrap">
            {formatDateTime(range.startTime).slice(0, 16)}
          </time>
          {" – "}
          <time dateTime={range.endTime} className="whitespace-nowrap">
            {formatDateTime(range.endTime).slice(0, 16)}
          </time>
        </p>
      </div>
      {query.loading ? (
        <Skeleton role="status" aria-label={t("common.loading")} className="h-40 w-full" />
      ) : query.error ? (
        <div className="flex flex-col items-center gap-2 py-6 text-xs">
          <span role="alert">{t("charts.failed_to_load")}</span>
          <RequestTrace traceId={query.traceId} />
          <Button size="sm" variant="outline" onClick={query.retry}>
            {t("charts.retry")}
          </Button>
        </div>
      ) : (
        children
      )}
    </div>
  );
}
