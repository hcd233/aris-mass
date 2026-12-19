"use client";

import { useEffect, useRef, type ComponentProps } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { Switch } from "@/components/ui/switch";
import { useMoonshotGlass } from "./use-moonshot-glass";
import type { GlassViewHandle } from "@/components/liquid-glass/controls/glass/runtime";

function ChoiceCanvas({ kind, checked }: { kind: "switch" | "checkbox"; checked?: boolean }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const view = useRef<GlassViewHandle | null>(null);
  useEffect(() => {
    const element = canvas.current;
    if (!element) return;
    const controller = new AbortController();
    void import("./choice-view")
      .then(({ mountChoice }) =>
        controller.signal.aborted ? null : mountChoice(element, kind, controller.signal),
      )
      .then((handle) => {
        if (controller.signal.aborted) handle?.dispose();
        else view.current = handle ?? null;
      })
      .catch(() => {
        // WebGL2 上下文创建失败，保留 Base UI 的选中状态。
      });
    return () => {
      controller.abort();
      view.current?.dispose();
      view.current = null;
    };
  }, [kind]);
  useEffect(() => view.current?.invalidate(), [checked]);
  return (
    <canvas
      ref={canvas}
      data-theme="dark"
      data-glass-control={kind}
      aria-hidden="true"
      className="pointer-events-none absolute size-0 max-w-none"
    />
  );
}

export function GlassSwitch(props: ComponentProps<typeof Switch>) {
  const glass = useMoonshotGlass();
  return (
    <Switch {...props}>{glass && <ChoiceCanvas kind="switch" checked={props.checked} />}</Switch>
  );
}

export function GlassCheckbox(props: ComponentProps<typeof Checkbox>) {
  const glass = useMoonshotGlass();
  return (
    <Checkbox {...props}>
      {glass && <ChoiceCanvas kind="checkbox" checked={props.checked} />}
    </Checkbox>
  );
}
