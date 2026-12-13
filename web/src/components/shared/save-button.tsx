"use client";

import { useRef, useState } from "react";
import { ArrowRight, Check, RotateCw } from "lucide-react";
import { toast } from "sonner";
import { useGlassButton } from "@/components/glass/use-glass-button";
import { LocaleStableText } from "@/components/locale-stable-text";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { ApiError } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { useT } from "@/lib/i18n";
import { cn } from "@/lib/utils";

/** 保存结果只属于发起请求的那份草稿。对象值须随编辑不可变更新。 */
export function SaveButton<T>({
  value,
  onSave,
  label,
  successMessage,
  errorTitle,
  disabled,
}: {
  value: T;
  /** 返回服务端确认的值，响应缺少预期数据时返回 undefined。 */
  onSave: (draft: T) => Promise<T | undefined>;
  label: string;
  successMessage: string;
  errorTitle: string;
  disabled?: boolean;
}) {
  const t = useT();
  const { glass, ref } = useGlassButton<HTMLButtonElement>();
  const inFlight = useRef(false);
  const [result, setResult] = useState<"pending" | { value: T; status: "saved" | "error" }>();
  const status =
    result === "pending" ? result : result && result.value === value ? result.status : "idle";
  const pending = status === "pending";
  const merged = pending || status === "saved";

  async function save() {
    // 同一轮事件里连续触发时，disabled 还没有写入 DOM。
    if (disabled || merged || inFlight.current) return;
    inFlight.current = true;
    setResult("pending");
    try {
      const saved = await onSave(value);
      if (saved === undefined) {
        setResult({ value, status: "error" });
        toast.error(errorTitle);
        return;
      }
      setResult({ value: saved, status: "saved" });
      toast.success(successMessage);
    } catch (err) {
      setResult({ value, status: "error" });
      if (!(err instanceof ApiError && err.notified)) showErrorToast(err, { title: errorTitle });
    } finally {
      inFlight.current = false;
    }
  }

  const labels = {
    idle: label,
    pending: t("common.saving"),
    saved: t("common.saved"),
    error: t("common.retry"),
  };
  const Icon = { idle: ArrowRight, pending: Spinner, saved: Check, error: RotateCw }[status];
  return (
    <Button
      ref={ref}
      type="button"
      onClick={save}
      disabled={disabled || merged}
      aria-busy={pending}
      data-glass-host={glass ? "" : undefined}
      className="relative aria-busy:disabled:opacity-100 data-glass-host:rounded-full data-glass-host:pr-15"
    >
      {glass && (
        <glass.GlassLayer material="tinted" droplet={merged ? "merged" : "apart"} pull={false} />
      )}
      <span className={cn("grid transition-transform", glass && merged && "translate-x-3")}>
        {Object.entries(labels).map(([key, text]) => (
          <span
            key={key}
            aria-hidden={key !== status}
            className="col-start-1 row-start-1 transition-none aria-hidden:invisible"
          >
            <LocaleStableText text={text} />
          </span>
        ))}
      </span>
      {glass && (
        <span
          aria-hidden="true"
          data-glass-drop=""
          className={cn(
            "pointer-events-none absolute right-0 grid size-9 place-items-center transition-transform",
            merged && "-translate-x-1",
          )}
        >
          <Icon />
        </span>
      )}
    </Button>
  );
}
