"use client";

import { useRef, useState } from "react";
import { ActionButton } from "@/components/glass/action-button";
import { toast } from "sonner";
import { ApiError } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { useT } from "@/lib/i18n";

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
  const [successes, setSuccesses] = useState(0);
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
      setSuccesses((count) => count + 1);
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
  return (
    <ActionButton
      status={status}
      labels={labels}
      onClick={save}
      disabled={disabled}
      pulse={successes}
    />
  );
}
