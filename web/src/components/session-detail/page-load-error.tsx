"use client";

import { RequestTrace } from "@/components/request-trace";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";

export function PageLoadError({ traceId, onRetry }: { traceId?: string; onRetry: () => void }) {
  const t = useT();
  return (
    <Alert className="mx-auto flex w-fit max-w-full flex-wrap items-center justify-center gap-3">
      <AlertTitle>{t("charts.failed_to_load")}</AlertTitle>
      <RequestTrace traceId={traceId} />
      <Button variant="outline" size="sm" onClick={onRetry}>
        {t("common.retry")}
      </Button>
    </Alert>
  );
}
