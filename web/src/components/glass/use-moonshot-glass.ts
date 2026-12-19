"use client";

import { useEffect, useState } from "react";
import { isGlassMotionAllowed, useGlassMotion } from "@/lib/motion/tier-store";
import { useTheme } from "@/lib/theme";

type Glass = typeof import("./moonshot-glass");
let loading: Promise<Glass> | undefined;

// 控件先以原生形态工作。加载完成时再次核对设备信号，避免在用户关掉动效后创建上下文。
export function useGlassKit(active = true) {
  const allowed = useGlassMotion() && active;
  const [glass, setGlass] = useState<Glass | null>(null);
  useEffect(() => {
    if (!allowed || glass) return;
    let disposed = false;
    loading ??= import("./moonshot-glass");
    void loading
      .then((kit) => {
        if (!disposed && isGlassMotionAllowed() && kit.getGlassEngine()) setGlass(kit);
      })
      .catch(() => {
        // 分块不可用时保留原生交互，下一次激活允许重试。
        loading = undefined;
      });
    return () => {
      disposed = true;
    };
  }, [allowed, glass]);
  return allowed ? glass : null;
}

export function useMoonshotGlass(active = true) {
  const { theme } = useTheme();
  return useGlassKit(active && theme === "moonshot");
}
