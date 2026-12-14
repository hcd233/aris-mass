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

/* 换肤会一次性重新匹配 [data-theme] 规则：不标记的话，表格逐行、图表点火、导航错峰等
 * 挂载入场动画会在新画面里整页重播（实测门户/仪表盘页 140+ 个动画同时起跑）。
 * 给页面上已可见的这类元素打上 data-enter-skip 跳过重放；之后挂载的新节点不受影响。 */
const ENTRY_ANIMATED = [
  ".motion-title",
  ".nav-items > *",
  '[data-slot="table-body"] > [data-slot="table-row"]',
  '[data-slot="table-container"]',
  '[data-slot="alert"]',
  '[data-slot="empty"] [data-slot="empty-icon"]',
  '[data-slot="empty"] [data-slot="empty-title"]',
  '[data-slot="empty"] [data-slot="empty-description"]',
  "[data-sonner-toast]",
  ".ratio-track",
  ".recharts-area-area",
  ".recharts-line-curve",
  ".turn-enter",
  '[data-slot="toggle"][data-pressed]',
  '[data-slot="toggle-group-item"][data-pressed]',
  ".login-stage .login-mark",
  ".login-stage .login-title .split-char",
  ".login-stage .login-at",
].join(", ");

function quietEntryAnimations(): void {
  for (const el of document.querySelectorAll(ENTRY_ANIMATED)) {
    if (el.hasAttribute("data-enter-skip")) continue;
    // 折叠中的分组等隐藏节点不标记：之后展开时仍应播放入场动画。
    if (el.getClientRects().length === 0) continue;
    el.setAttribute("data-enter-skip", "");
  }
}

const noop = () => {};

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
  // 换肤前标记在场入场元素，避免主题规则重匹配触发整页入场动画重播。
  const quiet = key === "theme" ? quietEntryAnimations : noop;
  if (current === next || !isGlassMotionAllowed()) {
    quiet();
    apply();
    return;
  }
  const started = sweepPage({
    from: "center",
    at: origin ?? { x: window.innerWidth / 2, y: window.innerHeight / 2 },
    colors: theme === "moonshot" ? colors.moonshot : colors.anthropic,
    // 偏好切换不拍整页 DOM 快照、不做透镜/模糊：只画波色层，页面由 View Transition 快照承接。
    bare: true,
    tune: {
      wave: {
        anticipation: 0.12,
        travel: key === "locale" ? 1 : 1.4,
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
      if (revision[key] !== id) return;
      quiet();
      flushSync(apply);
    },
  });
  if (!started) {
    quiet();
    apply();
  }
}
