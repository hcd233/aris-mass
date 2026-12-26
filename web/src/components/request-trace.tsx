"use client";

import { CopyButton } from "@/components/ui/copy-button";
import { validTraceId } from "@/lib/api-errors";
import { useT } from "@/lib/i18n";

export function RequestTrace({ traceId }: { traceId?: string }) {
  const t = useT();
  const id = validTraceId(traceId);
  if (!id) return null;
  return (
    <span className="mt-1 flex min-w-0 max-w-full items-center gap-1 text-xs font-normal whitespace-normal">
      <span className="min-w-0">
        Trace ID: <code className="break-all select-all">{id}</code>
      </span>
      <CopyButton
        value={id}
        ariaLabel={t("error.copy_trace_id")}
        variant="icon"
        className="shrink-0 pointer-coarse:size-8"
      />
    </span>
  );
}
