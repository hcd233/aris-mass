"use client";

import type { ReactNode } from "react";
import { RotateCw } from "lucide-react";
import { useT } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

import { RequestTrace } from "@/components/request-trace";

export interface PanelProps {
  title: ReactNode;
  action?: ReactNode;
  footer?: ReactNode;
  loading?: boolean;
  error?: boolean;
  traceId?: string;
  empty?: boolean;
  /** 空态文案；缺省为「暂无数据」（Monitor 等实时页用「正在采集…」） */
  emptyLabel?: ReactNode;
  onRetry?: () => void;
  className?: string;
  bodyClassName?: string;
  children?: ReactNode;
}

/**
 * Dashboard 面板外壳：紧凑标题行 + 自适应高度主体（min-h-0，供图表 100% 撑满）。
 * 首次加载显示骨架；后续刷新保留旧数据（避免整屏闪烁），失败时给重试入口。
 */
export function Panel({
  title,
  action,
  footer,
  loading,
  error,
  traceId,
  empty,
  emptyLabel,
  onRetry,
  className,
  bodyClassName,
  children,
}: PanelProps) {
  const t = useT();
  const showSkeleton = loading && empty;
  return (
    <Card size="sm" className={cn("min-h-0 min-w-0 data-[size=sm]:gap-2", className)}>
      <div className="flex min-h-7 flex-wrap items-center justify-between gap-x-2 gap-y-1.5 px-3">
        <h2 className="text-[13px] leading-snug font-semibold text-balance text-foreground">
          {title}
        </h2>
        {action}
      </div>
      <div className={cn("relative min-h-0 flex-1 px-3", bodyClassName)} aria-busy={loading}>
        {showSkeleton ? (
          <Skeleton className="h-full min-h-24 w-full" />
        ) : error && empty ? (
          <div className="flex h-full min-h-24 flex-col items-center justify-center gap-2 text-xs text-muted-foreground">
            <span role="alert" className="text-negative">
              {t("charts.failed_to_load")}
            </span>
            <RequestTrace traceId={traceId} />
            {onRetry && (
              <Button variant="outline" size="xs" onClick={onRetry}>
                <RotateCw />
                {t("charts.retry")}
              </Button>
            )}
          </div>
        ) : empty ? (
          <div className="flex h-full min-h-24 items-center justify-center text-xs text-muted-foreground">
            {emptyLabel ?? t("dashboard.no_data")}
          </div>
        ) : (
          children
        )}
      </div>
      {footer && !showSkeleton && (
        <div className="px-3 text-[11px] text-muted-foreground">{footer}</div>
      )}
    </Card>
  );
}
