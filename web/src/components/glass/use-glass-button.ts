"use client";

import { useCallback, useLayoutEffect, useRef, type Ref } from "react";
import { useMoonshotGlass } from "./use-moonshot-glass";

function clearHost(node: HTMLElement | null) {
  node?.style.removeProperty("scale");
  node?.style.removeProperty("translate");
}

function assignRef<T>(target: Ref<T> | undefined, node: T | null) {
  if (!target) return;
  if (typeof target === "function") target(node);
  else target.current = node;
}

/** 异步画布卸载后，渲染器不能再通过 parentElement 找到宿主。 */
export function useGlassHost<T extends HTMLElement>(enabled: boolean, forwarded?: Ref<T>) {
  const host = useRef<T | null>(null);
  const forwardedRef = useRef(forwarded);
  const synced = useRef<{ target?: Ref<T>; node: T | null }>({ node: null });
  const ref = useCallback((node: T | null) => {
    const previous = host.current;
    if (previous && previous !== node) clearHost(previous);
    host.current = node;
    const target = forwardedRef.current;
    const last = synced.current;
    if (last.target === target && last.node === node) return;
    synced.current = { target, node };
    assignRef(target, node);
  }, []);
  useLayoutEffect(() => {
    if (forwardedRef.current === forwarded) return;
    assignRef(synced.current.target, null);
    forwardedRef.current = forwarded;
    synced.current = { target: forwarded, node: host.current };
    assignRef(forwarded, host.current);
  }, [forwarded]);
  useLayoutEffect(() => {
    if (!enabled) {
      clearHost(host.current);
      return;
    }
    return () => clearHost(host.current);
  }, [enabled]);
  return ref;
}

export function useGlassButton<T extends HTMLElement>(active = true, forwarded?: Ref<T>) {
  const glass = useMoonshotGlass(active);
  const ref = useGlassHost<T>(!!glass, forwarded);
  return { glass, ref };
}
