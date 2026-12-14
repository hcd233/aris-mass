"use client";

import { useImperativeHandle, useLayoutEffect, useRef, type Ref } from "react";
import { useMoonshotGlass } from "./use-moonshot-glass";

/** 异步画布卸载后，渲染器不能再通过 parentElement 找到宿主。 */
export function useGlassHost<T extends HTMLElement>(enabled: boolean, forwarded?: Ref<T>) {
  const ref = useRef<T>(null);
  useImperativeHandle(forwarded, () => ref.current!, []);
  useLayoutEffect(() => {
    const host = ref.current;
    if (!enabled || !host) return;
    return () => {
      host.style.removeProperty("scale");
      host.style.removeProperty("translate");
    };
  }, [enabled]);
  return ref;
}

export function useGlassButton<T extends HTMLElement>(active = true, forwarded?: Ref<T>) {
  const glass = useMoonshotGlass(active);
  const ref = useGlassHost<T>(!!glass, forwarded);
  return { glass, ref };
}
