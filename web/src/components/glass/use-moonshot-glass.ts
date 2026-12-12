"use client";

import { useEffect, useState } from "react";
import { useMotionTier } from "@/lib/motion/tier-store";
import { useTheme } from "@/lib/theme";

type Glass = typeof import("./moonshot-glass");

/** 保留原控件和首帧。只有共享引擎可用时才切换滑块和按钮的交互。 */
export function useMoonshotGlass(active = true) {
  const { theme } = useTheme();
  const tier = useMotionTier();
  const enabled = active && theme === "moonshot" && tier === "immersive";
  const [glass, setGlass] = useState<Glass | null>(null);

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    import("./moonshot-glass")
      .then((kit) => {
        if (!cancelled && kit.getGlassEngine()) setGlass(kit);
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
