"use client";

import { Radio } from "@base-ui/react/radio";
import { useRef } from "react";
import { useMoonshotGlass } from "@/components/glass/use-moonshot-glass";
import { useSegmentThumb } from "@/components/motion/use-segment-thumb";
import { RadioGroup } from "@/components/ui/radio-group";
import { toggleVariants } from "@/components/ui/toggle";
import { cn } from "@/lib/utils";

/** 即时生效的分段选择。使用自定义日期时，预设组没有选中项。 */
export function SegmentedChoice<T extends string>({
  label,
  options,
  value,
  onValueChange,
  size = "default",
  className,
}: {
  label: string;
  options: readonly { value: T; label: string; shortLabel?: string }[];
  value: T | null;
  onValueChange: (value: T) => void;
  size?: "default" | "sm" | "compact";
  className?: string;
}) {
  const glass = useMoonshotGlass();
  const thumbRef = useSegmentThumb<HTMLDivElement>(!glass);
  const pickedByLens = useRef(false);

  return (
    <RadioGroup
      ref={thumbRef}
      aria-label={label}
      data-slot="toggle-group"
      data-variant="segmented"
      data-glass-host={glass ? "" : undefined}
      value={value ?? ""}
      onValueChange={(next: T) => {
        if (next !== value) onValueChange(next);
      }}
      onPointerDownCapture={() => {
        pickedByLens.current = false;
      }}
      onKeyDown={(event) => {
        // Base UI RadioGroup 处理方向键，补回原 ToggleGroup 的首尾键。
        if (event.key !== "Home" && event.key !== "End") return;
        if (event.altKey || event.ctrlKey || event.metaKey) return;
        event.preventDefault();
        const radios = event.currentTarget.querySelectorAll<HTMLElement>('[role="radio"]');
        radios[event.key === "Home" ? 0 : radios.length - 1]?.click();
      }}
      className={cn(
        "relative isolate flex w-fit items-center gap-0.5 rounded-lg bg-muted p-0.5",
        size === "sm" && "gap-0",
        className,
      )}
    >
      {glass && <glass.GlassLens value={value} />}
      {options.map((option) => {
        const checked = option.value === value;
        return (
          <Radio.Root
            key={option.value}
            value={option.value}
            aria-label={option.shortLabel ? option.label : undefined}
            data-pressed={!glass && checked ? "" : undefined}
            onClickCapture={(event) => {
              // 透镜和首尾键调用 click() 时不会自动转移焦点。松手后的原生点击
              // 还可能落在另一个宽度不同的格子上，不能让它覆盖拖动的选择。
              if (!event.isTrusted) {
                pickedByLens.current = true;
                event.currentTarget.focus();
              } else if (pickedByLens.current && event.detail > 0) {
                event.preventDefault();
                event.stopPropagation();
              }
            }}
            className={cn(
              toggleVariants({ variant: "segmented", size: size === "default" ? "default" : "sm" }),
              "relative shrink-0 select-none aria-checked:text-foreground [[data-glass-traveling]_&]:text-muted-foreground",
              size === "compact" && "h-6 px-2 text-[11px] max-sm:px-1.5",
            )}
          >
            {glass && checked && (
              <span
                aria-hidden="true"
                data-glass-highlight=""
                className="absolute inset-0 rounded-[inherit] bg-[color-mix(in_srgb,var(--foreground)_16%,var(--background))] ring-1 ring-inset ring-border [[data-glass-moving]_&]:opacity-0"
              />
            )}
            <span
              className={cn(
                "relative",
                option.shortLabel && "max-sm:hidden @max-[34rem]/filters:hidden",
              )}
            >
              {option.label}
            </span>
            {option.shortLabel && (
              <span className="relative sm:hidden @max-[34rem]/filters:inline!">
                {option.shortLabel}
              </span>
            )}
          </Radio.Root>
        );
      })}
    </RadioGroup>
  );
}
