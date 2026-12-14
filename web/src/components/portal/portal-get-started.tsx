"use client";

import { useState } from "react";
import { useMoonshotGlass } from "@/components/glass/use-moonshot-glass";
import { Badge } from "@/components/ui/badge";
import { useT } from "@/lib/i18n";
import { PORTAL_CLIENTS, PORTAL_SECTION_IDS, PORTAL_STEPS, type PortalStepKey } from "@/lib/portal";
import { cn } from "@/lib/utils";
import { PortalSectionHead } from "./portal-hero";
import { Reveal } from "./reveal";
import { ApiKeyScene, SessionScene, TerminalScene, UpstreamScene } from "./step-scenes";

const STEP_CHIP_COUNT: Record<PortalStepKey, number> = {
  login: 3,
  upstream: 4,
  install: 0,
  use: 4,
};
const SCENES: Record<PortalStepKey, () => React.ReactNode> = {
  login: ApiKeyScene,
  upstream: UpstreamScene,
  install: TerminalScene,
  use: SessionScene,
};

function StepChips({ k }: { k: PortalStepKey }) {
  const t = useT();
  const labels =
    k === "install"
      ? PORTAL_CLIENTS.map((c) => c.label)
      : Array.from({ length: STEP_CHIP_COUNT[k] }, (_, i) => t(`portal.step.${k}.chip_${i + 1}`));
  return (
    <ul className="mt-3 flex flex-wrap gap-1.5">
      {labels.map((l) => (
        <li key={l}>
          <Badge variant="outline">{l}</Badge>
        </li>
      ))}
    </ul>
  );
}

export function PortalGetStarted() {
  const t = useT();
  const glass = useMoonshotGlass();
  const [current, setCurrent] = useState(0);
  const key = PORTAL_STEPS[current];
  const Scene = SCENES[key];

  return (
    <section id={PORTAL_SECTION_IDS.getStarted} className="scroll-mt-24 px-5 pt-24 pb-10 sm:px-8">
      <div className="mx-auto max-w-6xl">
        <Reveal>
          <PortalSectionHead
            eyebrowKey="portal.steps.eyebrow"
            titleKey="portal.steps.heading"
            subtitleKey="portal.steps.subtitle"
          />
        </Reveal>
        <Reveal className="grid items-start gap-10 lg:grid-cols-[1fr_1.05fr] lg:gap-12">
          <ol className={cn("flex flex-col", glass && "gap-2")}>
            {PORTAL_STEPS.map((k, i) => {
              const on = i === current;
              return (
                <li
                  key={k}
                  data-glass-host={glass ? "" : undefined}
                  className={cn(
                    "border-t last:border-b",
                    glass
                      ? "-mx-3 rounded-2xl border-transparent px-3 [--glass-tint:var(--secondary)]"
                      : "border-border",
                    glass &&
                      !on &&
                      "[--glass-tint:var(--background)] hover:[--glass-tint:var(--secondary)]",
                  )}
                >
                  {glass && (
                    <glass.GlassLayer
                      material="clear"
                      tint={0.65}
                      blur={6}
                      swell={false}
                      slack={{ y: 160 }}
                    />
                  )}
                  <button
                    type="button"
                    aria-expanded={on}
                    aria-disabled={on || undefined}
                    aria-controls={`portal-step-${k} portal-step-window`}
                    onClick={() => setCurrent(i)}
                    className="group grid w-full grid-cols-[2.75rem_1fr] gap-1 py-5 text-left focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:outline-none"
                  >
                    <span
                      className={cn(
                        "pt-1 font-mono text-sm",
                        on
                          ? "font-semibold text-primary-ink underline decoration-2 underline-offset-4"
                          : "text-muted-foreground group-hover:text-foreground",
                      )}
                    >
                      {String(i + 1).padStart(2, "0")}
                    </span>
                    <span>
                      <span className="block text-xl font-medium tracking-tight text-foreground">
                        {t(`portal.step.${k}.title`)}
                      </span>
                    </span>
                  </button>
                  <div
                    id={`portal-step-${k}`}
                    inert={!on}
                    className={cn(
                      "grid",
                      on ? "grid-rows-[1fr]" : "grid-rows-[0fr]",
                      glass && "transition-[grid-template-rows] duration-250 ease-out",
                    )}
                  >
                    <div className="overflow-hidden">
                      <div className="pb-5 pl-12">
                        <p className="text-[0.9375rem] leading-relaxed text-muted-foreground">
                          {t(`portal.step.${k}.desc`)}
                        </p>
                        <StepChips k={k} />
                      </div>
                    </div>
                  </div>
                </li>
              );
            })}
          </ol>

          {/* 卡片只作底层，快照需跳过整个窗口，避免旧步骤的文字留在玻璃里。 */}
          <div
            id="portal-step-window"
            data-glass-skip=""
            className={cn(
              "relative isolate overflow-hidden rounded-[1.375rem] bg-card shadow-md lg:sticky lg:top-24",
              !glass && "ring-1 ring-border/60",
            )}
          >
            {glass && (
              <glass.GlassCard
                aria-hidden="true"
                className="pointer-events-none absolute inset-0 -z-10 rounded-[inherit] not-data-glass-ready:bg-card"
              />
            )}
            <div className="flex h-11 items-center gap-2 border-b border-border px-4">
              {[0, 1, 2].map((d) => (
                <span key={d} aria-hidden="true" className="size-2.5 rounded-full bg-border" />
              ))}
              <span className="ml-2.5 text-xs text-muted-foreground">
                {t(`portal.step.${key}.window`)}
              </span>
            </div>
            <div key={key} className="portal-rise flex min-h-[26rem] flex-col gap-2.5 p-5 sm:p-6">
              <Scene />
            </div>
          </div>
        </Reveal>
      </div>
    </section>
  );
}
