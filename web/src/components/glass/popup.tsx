"use client";

import {
  createContext,
  useContext,
  useState,
  type AnimationEvent,
  type ReactNode,
  type Ref,
} from "react";
import type { GlassPopup } from "@/components/liquid-glass/glass-popup";
import { useGlassHost } from "./use-glass-button";
import { stabilizeLabels } from "@/components/locale-stable-text";
import { useMoonshotGlass } from "./use-moonshot-glass";

export type GlassOpening = "grow" | "stretch";
const PopupContext = createContext<{
  opening: GlassOpening;
  anchor: ReactNode;
  surface: ReactNode;
} | null>(null);

export function PopupScope({
  opening,
  active = true,
  children,
}: {
  opening: GlassOpening;
  active?: boolean;
  children: ReactNode;
}) {
  const glass = useMoonshotGlass(active);
  const [popup, connect] = useState<GlassPopup | null>(null);
  return (
    <PopupContext.Provider
      value={{
        opening,
        anchor: glass && <glass.PopupAnchor opening={opening} connect={connect} />,
        surface: glass && popup && <glass.GlassPopupSurface popup={popup} />,
      }}
    >
      {children}
    </PopupContext.Provider>
  );
}

export function usePopupTrigger(children: ReactNode, forwarded?: Ref<HTMLButtonElement>) {
  const scope = useContext(PopupContext);
  const anchor = scope?.anchor;
  const ref = useGlassHost<HTMLButtonElement>(!!anchor, anchor ? forwarded : undefined);
  if (!scope) return {};
  if (!anchor) return { ref: forwarded };
  return {
    ref,
    "data-glass-host": "",
    children: (
      <>
        {anchor}
        {stabilizeLabels(children)}
      </>
    ),
  };
}

/** 当前弹层是否启用玻璃交互。 */
export function usePopupEnhanced() {
  const scope = useContext(PopupContext);
  return !!scope?.surface;
}

// Base UI 只等待根节点的动画。上游在回收完成时 finish 子元素的 glass-hold。
// 让根节点同时结束，CSS 时限仅用于中断或丢失 WebGL 上下文的情况。
export function finishExit(event: AnimationEvent<HTMLElement>) {
  if (
    event.animationName !== "glass-hold" ||
    !(event.target instanceof HTMLElement) ||
    event.target.parentElement !== event.currentTarget
  )
    return;
  for (const animation of event.currentTarget.getAnimations()) {
    if (animation instanceof CSSAnimation && animation.animationName === "glass-popup-exit")
      animation.finish();
  }
}

export function usePopupSurface(children: ReactNode) {
  const scope = useContext(PopupContext);
  const surface = scope?.surface;
  if (!scope || !surface) return { stretch: false, props: {} };
  return {
    stretch: scope.opening === "stretch",
    props: {
      "data-glass-popup": "",
      "data-glass-skip": "",
      onAnimationEndCapture: finishExit,
      children: (
        <>
          {surface}
          <div
            data-glass-list=""
            className="flex max-h-[inherit] flex-col gap-[inherit] overflow-x-hidden overflow-y-auto"
          >
            {children}
          </div>
        </>
      ),
    },
  };
}
