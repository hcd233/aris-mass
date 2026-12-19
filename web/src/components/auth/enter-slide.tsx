"use client";

import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useMoonshotGlass } from "@/components/glass/use-moonshot-glass";
import { loadSweep } from "@/lib/motion/sweep-loader";
import { useGlassMotion } from "@/lib/motion/tier-store";
import { cn } from "@/lib/utils";

const CONFIRM_THRESHOLD = 0.9;

export type EnterSlideProps = {
  instruction: string;
  pendingLabel: string;
  errorLabel: string;
  onConfirm: () => Promise<void> | void;
};

function PlainEnterSlide({ instruction, pendingLabel, errorLabel, onConfirm }: EnterSlideProps) {
  const [value, setValue] = useState(0);
  const [state, setState] = useState<"idle" | "pending" | "error">("idle");
  const running = useRef(false);

  const dragging = useRef(false);
  const reset = () => {
    dragging.current = false;
    if (!running.current) setValue(0);
  };

  const confirm = async () => {
    if (running.current) return;
    running.current = true;
    setValue(1);
    setState("pending");
    try {
      await onConfirm();
    } catch {
      running.current = false;
      setValue(0);
      setState("error");
    }
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    void confirm();
  };

  const text = state === "pending" ? pendingLabel : state === "error" ? errorLabel : instruction;

  return (
    <div className="relative w-full">
      <input
        type="range"
        role="slider"
        min={0}
        max={100}
        step={1}
        value={Math.round(value * 100)}
        disabled={state === "pending"}
        aria-label={instruction}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(value * 100)}
        aria-valuetext={state === "pending" ? pendingLabel : undefined}
        aria-busy={state === "pending"}
        className="peer absolute inset-0 z-20 h-12 w-full cursor-grab touch-pan-y appearance-none bg-transparent opacity-0 disabled:cursor-default [&::-webkit-slider-thumb]:size-12 [&::-webkit-slider-thumb]:appearance-none [&::-moz-range-thumb]:size-12"
        onPointerDown={() => {
          dragging.current = true;
        }}
        onChange={(event) => {
          const next = Number(event.target.value) / 100;
          setValue(next);
          if (!dragging.current && next >= CONFIRM_THRESHOLD) void confirm();
        }}
        onPointerUp={(event) => {
          if (dragging.current && event.currentTarget.valueAsNumber >= CONFIRM_THRESHOLD * 100)
            void confirm();
          reset();
        }}
        onBlur={reset}
        onPointerCancel={reset}
        onKeyDown={onKeyDown}
      />
      <div
        data-enter-slide=""
        className="relative flex h-12 w-full items-center overflow-hidden rounded-full bg-black/[0.06] text-sm font-medium text-muted-foreground peer-focus-visible:ring-2 peer-focus-visible:ring-ring peer-focus-visible:ring-offset-2 dark:bg-white/[0.1]"
      >
        <span
          aria-hidden="true"
          className="absolute inset-y-0 left-0 rounded-full bg-primary text-primary-foreground"
          style={{ width: `${value * 100}%` }}
        />
        <span
          aria-hidden="true"
          className={cn(
            "relative z-10 ml-12 pr-10 whitespace-nowrap",
            value > 0.5 && "text-primary-foreground",
            state === "error" && "text-destructive",
          )}
        >
          {text}
        </span>
        <span aria-hidden="true" className="absolute inset-1">
          <span
            className="absolute top-0 left-0 grid size-10 place-items-center rounded-full bg-background text-foreground shadow-sm"
            style={{ left: `${value * 100}%`, transform: `translateX(-${value * 100}%)` }}
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth={2.25}
              strokeLinecap="round"
              strokeLinejoin="round"
              className="size-[18px]"
            >
              <path d="M9.5 5.5 16 12l-6.5 6.5" />
            </svg>
          </span>
        </span>
      </div>
    </div>
  );
}

export function EnterSlide(props: EnterSlideProps) {
  const glass = useMoonshotGlass();
  const allowPull = useGlassMotion();
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const slider = root.current?.querySelector('[role="slider"]');
    if (!allowPull || !slider) return;
    let disposed = false;
    let stop: (() => void) | undefined;
    void loadSweep().then((sweep) => {
      if (!disposed) stop = sweep?.pullPage(slider);
    });
    return () => {
      disposed = true;
      stop?.();
    };
  }, [glass, allowPull]);
  return (
    <div ref={root} className="w-full">
      {glass ? (
        <glass.GlassSlideToConfirm
          threshold={CONFIRM_THRESHOLD}
          size="md"
          className="w-full"
          fillClassName="bg-foreground text-background"
          pendingLabel={props.pendingLabel}
          errorLabel={props.errorLabel}
          onConfirm={props.onConfirm}
        >
          {props.instruction}
        </glass.GlassSlideToConfirm>
      ) : (
        <PlainEnterSlide {...props} />
      )}
    </div>
  );
}
