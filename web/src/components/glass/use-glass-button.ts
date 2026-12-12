"use client";

import { useLayoutEffect, useRef } from "react";
import { useMoonshotGlass } from "./use-moonshot-glass";

/** 玻璃层卸载后无法再找到原宿主，切换主题或动效档位时清除残留的悬停缩放。 */
export function useGlassButton<T extends HTMLElement>() {
  const glass = useMoonshotGlass();
  const ref = useRef<T>(null);
  useLayoutEffect(() => {
    if (!glass) ref.current?.style.removeProperty("scale");
  }, [glass]);
  return { glass, ref };
}
