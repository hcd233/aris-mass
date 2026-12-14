"use client";

import { useRef, useState } from "react";
import { Search, X } from "lucide-react";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { useT } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useMoonshotGlass } from "./use-moonshot-glass";

export function ClearableInput({
  id,
  value,
  onValueChange,
  placeholder,
  search = false,
}: {
  id?: string;
  value: string;
  onValueChange: (value: string) => void;
  placeholder?: string;
  search?: boolean;
}) {
  const glass = useMoonshotGlass();
  const input = useRef<HTMLInputElement>(null);
  const [composing, setComposing] = useState(false);
  const t = useT();
  const clearable = value !== "" && !composing;
  return (
    <InputGroup
      data-glass-host={glass ? "" : undefined}
      className={cn(
        !search && "h-9 bg-card",
        glass &&
          "rounded-full [--glass-tint:var(--card)] has-[input:focus-visible]:outline-2 has-[input:focus-visible]:outline-offset-2 has-[input:focus-visible]:outline-ring",
      )}
    >
      {glass && (
        <glass.GlassLayer
          material="clear"
          tint={0.8}
          blur={5}
          swell={false}
          droplet={clearable ? "apart" : "merged"}
        />
      )}
      {search && (
        <InputGroupAddon>
          <Search />
        </InputGroupAddon>
      )}
      <InputGroupInput
        ref={input}
        id={id}
        value={value}
        placeholder={placeholder}
        aria-label={search ? placeholder : undefined}
        onChange={(event) => onValueChange(event.target.value)}
        onCompositionStart={() => setComposing(true)}
        onCompositionEnd={() => setComposing(false)}
        className={cn("text-sm pointer-coarse:text-base", glass && "pr-14")}
      />
      {glass && (
        <button
          type="button"
          data-glass-drop=""
          aria-label={t("common.clear")}
          aria-hidden={!clearable || undefined}
          tabIndex={clearable ? 0 : -1}
          onPointerDown={(event) => event.preventDefault()}
          onClick={() => {
            if (!clearable) return;
            onValueChange("");
            input.current?.focus({ preventScroll: true });
          }}
          className={cn(
            "absolute -right-px grid place-items-center rounded-full text-muted-foreground transition-[scale,opacity] hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
            search ? "size-8" : "size-9",
            clearable ? "delay-100" : "pointer-events-none scale-50 opacity-0",
          )}
        >
          <X className="size-4" />
        </button>
      )}
    </InputGroup>
  );
}
