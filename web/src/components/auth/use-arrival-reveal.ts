"use client";

import { useEffect, useRef, useState } from "react";
import { consumeLoginHandoff, hasLoginHandoff } from "@/lib/motion/login-flow";
import { playArrivalSweep } from "@/lib/motion/login-transition";
import { sweepColorsForTheme } from "@/lib/motion/sweep-palette";
import { useTheme } from "@/lib/theme";

type Phase = "idle" | "cover" | "revealed";

export function useArrivalReveal(): { coverVisible: boolean } {
  const { theme } = useTheme();
  const [phase, setPhase] = useState<Phase>("idle");
  const started = useRef(false);

  /* eslint-disable react-hooks/set-state-in-effect -- 从 sessionStorage 的跨站交接标记恢复揭幕状态，需在挂载后才能读取 */
  useEffect(() => {
    if (!hasLoginHandoff()) return;
    consumeLoginHandoff();
    setPhase("cover");
  }, []);
  /* eslint-enable react-hooks/set-state-in-effect */

  useEffect(() => {
    if (phase !== "cover" || started.current) return;
    started.current = true;
    playArrivalSweep({
      colors: sweepColorsForTheme(theme),
      change: () => setPhase("revealed"),
    });
  }, [phase, theme]);

  return { coverVisible: phase === "cover" };
}
