import type { ReactNode } from "react";
import { MetricNumber } from "@/components/motion/metric-number";
import { Skeleton } from "@/components/ui/skeleton";
import { Sparkline } from "@/components/dashboard/sparkline";

export interface Metric {
  label: string;
  value: string;
  unit?: string;
  sub: string[];
  series: number[];
  previous?: number[];
  lineClass: string;
}

export function MetricStrip({ loading, children }: { loading: boolean; children: ReactNode }) {
  return (
    <dl
      aria-busy={loading}
      className="stagger-rise grid shrink-0 grid-cols-2 overflow-hidden rounded-xl border border-border bg-card text-card-foreground shadow-2xs md:grid-cols-3 xl:grid-cols-6"
    >
      {children}
    </dl>
  );
}

// 同一排共享四条基线；译文换行或有额外操作时，曲线仍贴在同一水平线上。
export function MetricCell({
  spec,
  loading,
  delta,
  action,
}: {
  spec: Metric;
  loading: boolean;
  delta?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="row-span-4 -mr-px -mb-px grid min-w-0 grid-rows-subgrid gap-y-1.5 border-r border-b border-border/80 px-3 py-3 2xl:px-4">
      <dt className="self-end text-xs font-medium text-balance text-foreground">{spec.label}</dt>
      {loading ? (
        <>
          <dd>
            <Skeleton className="h-8 w-2/3" />
          </dd>
          <dd className="flex flex-col gap-1.5">
            <Skeleton className="h-3 w-full" />
            <Skeleton className="h-3 w-3/4" />
            {action}
          </dd>
          <dd>
            <Skeleton className="h-6 w-full" />
          </dd>
        </>
      ) : (
        <>
          <dd className="@container flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 self-start tabular-nums">
            <span className="font-display text-[clamp(1.25rem,16cqw,1.875rem)] leading-tight font-medium tracking-tight wrap-anywhere text-foreground">
              <MetricNumber value={spec.value} />
              {spec.unit && (
                <span className="ml-1 font-sans text-xs text-muted-foreground">{spec.unit}</span>
              )}
            </span>
            {delta}
          </dd>
          <dd className="@container flex min-w-0 flex-col gap-0.5 text-[11px] leading-snug text-muted-foreground tabular-nums">
            {spec.sub.map((detail) => (
              <span key={detail} className="text-pretty">
                {detail}
              </span>
            ))}
            {action}
          </dd>
          <dd aria-hidden="true">
            <Sparkline values={spec.series} previous={spec.previous} className={spec.lineClass} />
          </dd>
        </>
      )}
    </div>
  );
}
