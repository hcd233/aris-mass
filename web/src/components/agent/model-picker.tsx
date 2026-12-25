"use client";

import { useState } from "react";
import { Slider } from "@base-ui/react/slider";
import { ArrowLeft, Check, ChevronRight, RotateCcw, Search, Zap } from "lucide-react";
import { TruncatedText } from "@/components/truncated-text";
import { Button } from "@/components/ui/button";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { useT } from "@/lib/i18n";
import type { AgentModelOption } from "@/lib/types";
import { cn } from "@/lib/utils";
import { canCompose } from "./catalog";
import { moveChoice } from "./destination-bar";
import { chooseModel, modelOptions } from "./model-selection";
import type { AgentSessionView } from "./use-agent-session";

function ModelList({ view, back }: { view: AgentSessionView; back(): void }) {
  const t = useT();
  const [query, setQuery] = useState("");
  const options = modelOptions(view.catalog?.models ?? [], query);
  const follow = t("agent.follow_native");
  const showFollow = follow.toLowerCase().includes(query.trim().toLowerCase());
  function row(label: string, model?: AgentModelOption) {
    const active = model
      ? view.modelChoice?.modelKey === model.key
      : view.modelChoice?.followNative;
    return (
      <Button
        key={model?.key ?? ""}
        type="button"
        variant="ghost"
        data-choice=""
        aria-current={active || undefined}
        className="h-auto min-h-9 w-full justify-start gap-2 rounded-xl px-2.5 py-2 text-left text-[13px] font-normal whitespace-normal aria-current:bg-foreground/10 pointer-coarse:min-h-11"
        onClick={() => {
          view.setModelChoice(
            model ? chooseModel(model, view.modelChoice?.effort) : { followNative: true },
          );
          back();
        }}
      >
        <span className="min-w-0 flex-1 break-all">{label}</span>
        {active && <Check aria-hidden data-icon="inline-end" className="text-primary-ink" />}
      </Button>
    );
  }
  return (
    <div className="flex min-h-0 flex-col gap-1" onKeyDown={moveChoice}>
      <div className="flex items-center gap-1">
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t("common.back")}
          onClick={back}
        >
          <ArrowLeft aria-hidden />
        </Button>
        <InputGroup className="h-9 flex-1 rounded-xl">
          <InputGroupAddon>
            <Search aria-hidden />
          </InputGroupAddon>
          <InputGroupInput
            type="search"
            autoFocus
            data-choice-search=""
            autoComplete="off"
            className="text-[13px] pointer-coarse:text-base"
            aria-label={t("agent.search_model")}
            placeholder={t("agent.search_model")}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
        </InputGroup>
      </div>
      <div key={query} className="min-h-0 overflow-y-auto overscroll-contain">
        {showFollow && row(follow)}
        {options.map(({ label, model }) => row(label, model))}
        {!options.length && !showFollow && (
          <p role="status" className="py-3 text-center text-xs text-muted-foreground">
            {t("agent.no_match")}
          </p>
        )}
      </div>
    </div>
  );
}

function EffortSlider({ model, view }: { model: AgentModelOption; view: AgentSessionView }) {
  const t = useT();
  const { efforts } = model;
  const index = efforts.indexOf(view.modelChoice?.effort ?? "");
  const select = (i: number) => view.setModelChoice({ modelKey: model.key, effort: efforts[i] });
  return (
    <Slider.Root
      className="mx-3.5"
      value={Math.max(0, index)}
      max={efforts.length - 1}
      step={1}
      onValueChange={select}
    >
      <Slider.Control
        className="flex h-9 w-full touch-none items-center rounded-lg select-none has-focus-visible:ring-2 has-focus-visible:ring-ring pointer-coarse:h-11"
        onPointerDown={(event) => {
          // 未知位置的占位值是 0；主动点第一档也要生效，即使数值本身没有变化。
          if (index < 0 && event.isPrimary && event.button === 0) select(0);
        }}
      >
        <Slider.Track className="relative h-1.5 w-full rounded-full bg-foreground/15">
          {index >= 0 && <Slider.Indicator className="h-full rounded-full bg-primary-ink" />}
          <div
            aria-hidden
            className="pointer-events-none absolute inset-y-0 -inset-x-0.5 flex items-center justify-between"
          >
            {efforts.map((level, i) => (
              <span
                key={level}
                className={cn(
                  "size-1 rounded-full",
                  i <= index ? "bg-popover/80" : "bg-muted-foreground",
                )}
              />
            ))}
          </div>
          <Slider.Thumb
            aria-label={t("agent.effort")}
            aria-valuetext={efforts[index] ?? t("agent.follow_native")}
            className={cn(
              "size-4 rounded-full",
              index >= 0 &&
                "bg-primary-foreground shadow-md ring-1 ring-foreground/20 moonshot:bg-primary",
            )}
            onKeyDown={(event) => {
              if (index < 0 && (event.key === "Home" || event.key.startsWith("Arrow"))) {
                event.preventDefault();
                select(0);
              }
            }}
          />
        </Slider.Track>
      </Slider.Control>
    </Slider.Root>
  );
}

export function AgentModelPicker({ view }: { view: AgentSessionView }) {
  const t = useT();
  const [panel, setPanel] = useState<"controls" | "list" | null>(null);
  const { catalog, selection, modelChoice } = view;
  const disabled = !canCompose(view);
  if (disabled && panel) setPanel(null);
  if (!selection.workspaceId || (!catalog?.modelSelection && !modelChoice)) return null;
  const model = catalog?.models?.find((m) => m.key === modelChoice?.modelKey);
  const name =
    model?.name ?? t(modelChoice?.modelKey ? "agent.select_model" : "agent.follow_native");
  const levels = model?.efforts.length ?? 0;
  const effort =
    modelChoice?.effort ??
    (levels === 1 ? model?.efforts[0] : levels ? t("agent.follow_native") : undefined);
  const label = t("agent.select_model");
  const full = model?.provider ? `${name} · ${model.provider}` : name;
  return (
    <Popover
      open={!!panel && !disabled}
      onOpenChange={(open) => setPanel(open ? "controls" : null)}
    >
      <PopoverTrigger
        type="button"
        data-level="model"
        disabled={disabled}
        aria-label={[label, full, effort].filter(Boolean).join(" · ")}
        className="flex h-8 min-w-0 max-w-[min(19rem,62%)] cursor-pointer items-center gap-1.5 rounded-xl px-2 text-[13px] text-foreground outline-hidden hover:bg-foreground/10 focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default disabled:opacity-60 data-popup-open:bg-foreground/10 max-sm:text-xs pointer-coarse:h-9"
      >
        <TruncatedText tooltip={full} side="bottom" className="min-w-0">
          {name}
        </TruncatedText>
        {effort && (
          <TruncatedText
            className="max-w-[48%] shrink-0 font-normal text-muted-foreground capitalize"
            side="bottom"
          >
            {effort}
          </TruncatedText>
        )}
      </PopoverTrigger>
      <PopoverContent
        positionMethod="fixed"
        side="top"
        align="end"
        collisionAvoidance={{ align: "shift" }}
        sideOffset={6}
        collisionPadding={12}
        data-panel="model"
        className="max-h-[min(22rem,var(--available-height))] w-[17rem] max-w-[calc(100vw-1.5rem)] gap-0 overflow-y-auto rounded-[18px] p-2 shadow-lg moonshot:bg-[color-mix(in_srgb,var(--background)_88%,var(--foreground))] moonshot:ring-foreground/15"
      >
        <PopoverTitle className="sr-only">{label}</PopoverTitle>
        {panel === "list" ? (
          <ModelList view={view} back={() => setPanel("controls")} />
        ) : (
          <>
            {levels > 0 && model && (
              <div className="grid grid-cols-[2rem_minmax(0,1fr)_2rem] items-center justify-items-center">
                <Zap aria-hidden strokeWidth={1.5} className="size-4" />
                <TruncatedText className="max-w-full font-semibold text-primary-ink capitalize">
                  {effort}
                </TruncatedText>
                {levels > 1 && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("agent.reset_effort")}
                    onClick={() => view.setModelChoice(chooseModel(model))}
                  >
                    <RotateCcw aria-hidden />
                  </Button>
                )}
              </div>
            )}
            <Button
              type="button"
              variant="ghost"
              autoFocus
              className="w-full min-w-0 gap-1 rounded-xl text-[13px] pointer-coarse:h-11"
              onClick={() => setPanel("list")}
            >
              <TruncatedText className="min-w-0" tooltip={full}>
                {name}
              </TruncatedText>
              <ChevronRight aria-hidden data-icon="inline-end" className="text-muted-foreground" />
            </Button>
            {model && levels > 1 && <EffortSlider model={model} view={view} />}
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}
