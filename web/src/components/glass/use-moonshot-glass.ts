"use client";

import { useEffect, useState, useSyncExternalStore } from "react";
import { useMotionTier } from "@/lib/motion/tier-store";
import { useTheme } from "@/lib/theme";

type Glass = typeof import("./moonshot-glass");

// 显示偏好只影响玻璃，不改变页面的动效档位。
const solidSurfaces =
  typeof window === "undefined"
    ? null
    : window.matchMedia("(forced-colors: active), (prefers-reduced-transparency: reduce)");

function subscribe(listener: () => void) {
  solidSurfaces?.addEventListener("change", listener);
  return () => solidSurfaces?.removeEventListener("change", listener);
}

function prefersSolid() {
  return solidSurfaces?.matches ?? true;
}

/** 保留原控件和首帧。只有共享引擎可用时才切换滑块和按钮的交互。 */
export function useMoonshotGlass(active = true) {
  const { theme } = useTheme();
  const tier = useMotionTier();
  const solid = useSyncExternalStore(subscribe, prefersSolid, () => true);
  const enabled = active && !solid && theme === "moonshot" && tier === "immersive";
  const [glass, setGlass] = useState<Glass | null>(null);

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    import("./moonshot-glass")
      .then((kit) => {
        if (!cancelled && !prefersSolid() && kit.getGlassEngine()) setGlass(kit);
      })
      .catch(() => {
        // 静态资源加载失败或浏览器禁用图形加速时继续使用 CSS。
      });
    return () => {
      cancelled = true;
    };
  }, [enabled]);

  return enabled ? glass : null;
}
