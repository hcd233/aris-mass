import { useLayoutEffect, useState } from "react";
import { api } from "@/lib/api-client";
import { useT } from "@/lib/i18n";
import type { ModelSpecPrefillRsp } from "@/lib/types";
import { createPrefillGuard, lookupFailure } from "./prefill";

// 每次开窗或切换目标，父组件通过 key 重挂载；旧请求不能借同名重新生效。
export function useModelPrefill() {
  const t = useT();
  const [guard] = useState(createPrefillGuard);
  const [busy, setBusy] = useState(false);
  const [hint, setHint] = useState<{ key: string; provider?: string }>();
  useLayoutEffect(
    () => () => {
      guard.invalidate();
      // Activity 隐藏后会保留 state，旧请求的 finally 已不能解除忙碌。
      setBusy(false);
    },
    [guard],
  );
  const invalidate = () => {
    guard.invalidate();
    setBusy(false);
    setHint(undefined);
  };
  const run = async (name: string, apply: (rsp: ModelSpecPrefillRsp) => string) => {
    if (!name || busy) return;
    const ticket = guard.begin();
    setBusy(true);
    setHint(undefined);
    try {
      const rsp = await api.prefillModelSpec(name);
      if (!guard.current(ticket)) return;
      const key = lookupFailure(rsp) ?? apply(rsp);
      setHint({ key, provider: rsp.sourceProvider });
    } catch {
      if (guard.current(ticket)) setHint({ key: "models.prefill_unavailable" });
    } finally {
      if (guard.current(ticket)) setBusy(false);
    }
  };
  const source = hint?.provider
    ? `${t("models.prefill_source").replace("{provider}", () => hint.provider ?? "")} · `
    : "";
  return { run, busy, invalidate, message: hint ? source + t(hint.key) : "" };
}
