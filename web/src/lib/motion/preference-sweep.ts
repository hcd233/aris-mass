import { flushSync } from "react-dom";
import { sweepPage, warmSweep } from "@/components/liquid-glass/glass-sweep";
import { isGlassMotionAllowed } from "./tier-store";

export interface Point {
  x: number;
  y: number;
}

export function centerOf(el: Element): Point {
  const r = el.getBoundingClientRect();
  return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
}

// 只在用户靠近偏好控件时利用空闲帧编译波纹着色器，无需预拍页面。
export function warmPreferenceSweep() {
  if (isGlassMotionAllowed()) warmSweep();
}

const colors = {
  anthropic: ["#8b7355", "#b5543a", "#d97757", "#faf8f5"],
  moonshot: ["#595959", "#6e7b8c", "#a8bdd8", "#ffeed9"],
};
const revision = { theme: 0, locale: 0 };

export function changePreference(
  key: keyof typeof revision,
  next: string,
  origin: Point | undefined,
  apply: () => void,
) {
  const root = document.documentElement;
  const current = key === "theme" ? root.dataset.theme : root.lang;
  const theme = key === "theme" ? next : root.dataset.theme;
  // 已排队的 View Transition 回调仍会执行。只覆盖同类偏好的旧操作。
  const id = ++revision[key];
  if (current === next || !isGlassMotionAllowed()) {
    apply();
    return;
  }
  const started = sweepPage({
    from: "center",
    at: origin ?? { x: window.innerWidth / 2, y: window.innerHeight / 2 },
    colors: theme === "moonshot" ? colors.moonshot : colors.anthropic,
    tune: {
      wave: {
        anticipation: 0.12,
        travel: key === "locale" ? 1 : 1.4,
        blur: key === "locale" ? 3 : 6,
        blurBehind: 72,
        lensWidth: 60,
        linger: 0,
        rimFade: 0.65,
        hairlineLinger: 0.12,
        hairlineFade: 0.65,
        particleCount: 24,
        particleLife: 0.8,
      },
    },
    work: Promise.resolve(),
    change: () => {
      if (revision[key] === id) flushSync(apply);
    },
  });
  if (!started) apply();
}
