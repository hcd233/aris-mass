"use client";

import { useGlassMotion } from "@/lib/motion/tier-store";
import { useTheme } from "@/lib/theme";
import * as glass from "./moonshot-glass";

export function useMoonshotGlass(active = true) {
  const { theme } = useTheme();
  return useGlassMotion(active && theme === "moonshot") ? glass : null;
}
