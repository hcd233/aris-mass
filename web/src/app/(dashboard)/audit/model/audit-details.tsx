"use client";

import { ListTree } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { useT } from "@/lib/i18n";
import { formatCost } from "@/lib/money";
import type { AuditLogItem } from "@/lib/types";
import { formatDurationMs, formatInteger } from "@/lib/utils";

type Translate = (key: string, fallback?: string) => string;

function hasCacheUsage(log: AuditLogItem) {
  return log.cacheReadInputTokens > 0 || log.cacheCreationInputTokens > 0 || log.cost != null;
}

function endpointLabel(t: Translate, name: string | undefined, seq: number | undefined) {
  if (name) return name;
  if (seq) return t("audit.routing.endpoint").replace("{seq}", String(seq));
  return t("audit.routing.anonymous");
}

export function AuditDetailsButton({ log }: { log: AuditLogItem }) {
  const t = useT();
  if (!log.routing?.events.length && !hasCacheUsage(log)) return null;

  return (
    <Dialog>
      <DialogTrigger
        render={
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={t("audit.details")}
            title={t("audit.details")}
          />
        }
      >
        <ListTree aria-hidden="true" />
      </DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="pr-10">{t("audit.details")}</DialogTitle>
        </DialogHeader>
        <AuditDetails log={log} />
      </DialogContent>
    </Dialog>
  );
}

export function AuditDetails({ log }: { log: AuditLogItem }) {
  const t = useT();
  const routing = log.routing;
  const usage = hasCacheUsage(log);
  if (!usage && !routing?.events.length) return null;

  const write12h = log.cacheCreation12hInputTokens ?? 0;
  const write30m = log.cacheCreationInputTokens - write12h;
  const hasCost = log.cost != null;
  const longCost = log.cacheWriteLongCost ?? 0;
  const shortCost = log.cacheCreationCost == null ? null : log.cacheCreationCost - longCost;
  const netSavings =
    log.uncachedInputCost != null &&
    log.inputCost != null &&
    log.cacheReadCost != null &&
    log.cacheCreationCost != null
      ? log.uncachedInputCost - log.inputCost - log.cacheReadCost - log.cacheCreationCost
      : null;

  return (
    <div className="flex min-w-0 flex-col gap-3 text-xs">
      {usage && (
        <section className="flex flex-col gap-1.5">
          <h3 className="font-medium">{t("audit.cache_usage")}</h3>
          <dl className="grid grid-cols-2 gap-3 rounded-md border border-border px-3 py-2">
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.tokens_net_input")}</dt>
              <dd className="tabular-nums">{formatInteger(log.inputTokens)}</dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.tokens_cache_read")}</dt>
              <dd className="tabular-nums">{formatInteger(log.cacheReadInputTokens)}</dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.tokens_cache_write")}</dt>
              <dd className="tabular-nums">{formatInteger(log.cacheCreationInputTokens)}</dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.tokens_output")}</dt>
              <dd className="tabular-nums">{formatInteger(log.outputTokens)}</dd>
            </div>
          </dl>
          {log.cacheCreationInputTokens > 0 && (
            <details className="rounded-md border border-border px-3 py-2">
              <summary className="cursor-pointer text-muted-foreground">
                {t("audit.cache_write_tiers")}
              </summary>
              <dl className="mt-1.5 grid grid-cols-2 gap-3">
                <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
                  <dt className="text-muted-foreground">{t("audit.cache_30m")}</dt>
                  <dd className="tabular-nums">
                    {formatInteger(write30m)}
                    {hasCost && ` · ${formatCost(shortCost, log.pricingCurrency)}`}
                  </dd>
                </div>
                <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
                  <dt className="text-muted-foreground">{t("audit.cache_12h")}</dt>
                  <dd className="tabular-nums">
                    {formatInteger(write12h)}
                    {hasCost && ` · ${formatCost(longCost, log.pricingCurrency)}`}
                  </dd>
                </div>
              </dl>
            </details>
          )}
        </section>
      )}

      {hasCost && (
        <section className="flex flex-col gap-1.5">
          <h3 className="flex items-center gap-2 font-medium">
            {t("audit.cost_title")}
            {log.cacheCostStatus && (
              <Badge variant="outline">{t(`audit.cost_status.${log.cacheCostStatus}`)}</Badge>
            )}
          </h3>
          <dl className="grid grid-cols-2 gap-3 rounded-md border border-border px-3 py-2">
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.cost.input")}</dt>
              <dd className="tabular-nums">{formatCost(log.inputCost, log.pricingCurrency)}</dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.cost.cache_read")}</dt>
              <dd className="tabular-nums">{formatCost(log.cacheReadCost, log.pricingCurrency)}</dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.cost.cache_write")}</dt>
              <dd className="tabular-nums">
                {formatCost(log.cacheCreationCost, log.pricingCurrency)}
              </dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="text-muted-foreground">{t("audit.cost.output")}</dt>
              <dd className="tabular-nums">{formatCost(log.outputCost, log.pricingCurrency)}</dd>
            </div>
            <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
              <dt className="font-medium">{t("audit.cost.total")}</dt>
              <dd className="tabular-nums font-medium">
                {formatCost(log.cost, log.pricingCurrency)}
              </dd>
            </div>
            {log.uncachedInputCost != null && (
              <div className="flex flex-wrap justify-between gap-x-2 gap-y-0.5">
                <dt className="text-muted-foreground">{t("audit.cost.uncached")}</dt>
                <dd className="tabular-nums">
                  {formatCost(log.uncachedInputCost, log.pricingCurrency)}
                </dd>
              </div>
            )}
            {netSavings != null && (
              <div className="col-span-2 flex flex-wrap justify-between gap-x-2 gap-y-0.5 border-t border-border pt-1.5">
                <dt className="text-muted-foreground">{t("audit.cost.net_savings")}</dt>
                <dd
                  className={`tabular-nums font-medium ${netSavings < 0 ? "text-destructive" : ""}`}
                >
                  {netSavings >= 0 ? "+" : ""}
                  {formatCost(netSavings, log.pricingCurrency)}
                </dd>
              </div>
            )}
          </dl>
        </section>
      )}

      {routing && routing.events.length > 0 && (
        <section className="flex min-w-0 flex-col gap-1.5">
          <h3 className="font-medium">{t("audit.routing")}</h3>
          <ol className="divide-y divide-border rounded-md border border-border">
            {routing.events.map((event, index) => (
              <li key={index} className="flex flex-col gap-1 px-3 py-2">
                <div className="flex items-start justify-between gap-2">
                  <span className="min-w-0 font-medium [overflow-wrap:anywhere]">
                    {endpointLabel(t, event.endpoint, event.endpointSeq)}
                  </span>
                  {event.statusCode && <Badge variant="outline">HTTP {event.statusCode}</Badge>}
                </div>
                <p className="text-muted-foreground [overflow-wrap:anywhere]">
                  {t(`audit.routing.reason.${event.reason}`)} ·{" "}
                  {event.action === "retry"
                    ? t("audit.routing.retry")
                    : t("audit.routing.fallback").replace(
                        "{endpoint}",
                        endpointLabel(t, event.nextEndpoint, event.nextEndpointSeq),
                      )}
                </p>
                <p className="text-muted-foreground tabular-nums">
                  {t(
                    event.action === "retry"
                      ? "audit.routing.request_time"
                      : "audit.routing.endpoint_time",
                  ).replace("{time}", formatDurationMs(event.durationMs))}
                  {event.backoffMs
                    ? ` · ${t("audit.routing.backoff").replace("{time}", formatDurationMs(event.backoffMs))}`
                    : ""}
                </p>
              </li>
            ))}
            {!!routing.omitted && (
              <li className="px-3 py-2 text-muted-foreground">
                {t("audit.routing.omitted").replace("{count}", formatInteger(routing.omitted))}
              </li>
            )}
          </ol>
          <div className="flex items-start justify-between gap-2 px-3 py-1">
            <div className="min-w-0 [overflow-wrap:anywhere]">
              <span className="text-muted-foreground">{t("audit.routing.final")}</span>{" "}
              <span className="font-medium">{log.endpoint || "—"}</span>
            </div>
            <Badge variant={log.isError ? "destructive" : "secondary"}>
              {t(log.isError ? "audit.routing.failed" : "audit.status_success")}
              {log.upstreamStatusCode > 0 && ` · ${log.upstreamStatusCode}`}
            </Badge>
          </div>
        </section>
      )}
    </div>
  );
}
