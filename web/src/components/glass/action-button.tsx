"use client";

import { ArrowRight, Check, RotateCw, type LucideIcon } from "lucide-react";
import { LocaleStableText } from "@/components/locale-stable-text";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { cn } from "@/lib/utils";
import { useGlassButton } from "./use-glass-button";

type Status = "idle" | "pending" | "saved" | "error";

/** 操作状态由调用方持有，按钮只负责水滴、图标和各语言的宽度预留。 */
export function ActionButton({
  labels,
  status,
  onClick,
  disabled,
  icon = ArrowRight,
  pulse,
}: {
  labels: Record<"idle" | "pending" | "error", string> & { saved?: string };
  status: Status;
  onClick: () => void;
  disabled?: boolean;
  icon?: LucideIcon;
  pulse?: number;
}) {
  const { glass, ref } = useGlassButton<HTMLButtonElement>();
  const pending = status === "pending";
  const saved = status === "saved";
  const merged = pending || saved;
  const Icon = { idle: icon, pending: Spinner, saved: Check, error: RotateCw }[status];
  return (
    <Button
      ref={ref}
      type="button"
      onClick={saved ? undefined : onClick}
      disabled={pending || !!disabled || (saved && !glass)}
      aria-disabled={saved || undefined}
      aria-busy={pending}
      data-glass-host={glass ? "" : undefined}
      className="relative aria-busy:disabled:opacity-100 data-glass-host:rounded-full data-glass-host:pr-15"
    >
      {glass && (
        <glass.GlassLayer material="tinted" droplet={merged ? "merged" : "apart"} pulse={pulse} />
      )}
      {!glass && icon !== ArrowRight && <Icon data-icon="inline-start" />}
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
          <glass.GlassSwap>
            <Icon />
          </glass.GlassSwap>
        </span>
      )}
    </Button>
  );
}
