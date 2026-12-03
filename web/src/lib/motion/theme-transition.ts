import { flushSync } from "react-dom";

/* Theme switch Signature Moment (spec §7.1): a View Transition that reveals
 * the new Motion World from the switch button — 日蚀 (eclipse, → moonshot)
 * or 墨染 (ink wash, → anthropic). The edge layer (.vt-edge, CSS in
 * styles/motion-signature.css) only exists in the new state and carries its
 * own view-transition-name; since the new view is rendered live, its CSS
 * animation drives the corona / wet-ink ring frame by frame. Locale
 * switching has its own plain cross-fade (locale-transition.ts). */

export interface Point {
  x: number;
  y: number;
}

/** Viewport center of a clicked control: where a theme / locale reveal starts. */
export function centerOf(el: Element): Point {
  const r = el.getBoundingClientRect();
  return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
}

/** Distance from the origin to the farthest viewport corner. */
export function revealRadius(x: number, y: number, w: number, h: number): number {
  return Math.hypot(Math.max(x, w - x), Math.max(y, h - y));
}

const VT_VARS = ["--vt-x", "--vt-y", "--vt-r"];
let active: ViewTransition | null = null;
let edge: HTMLElement | null = null;

function reset(root: HTMLElement): void {
  active = null;
  edge?.remove();
  edge = null;
  delete root.dataset.vt;
  for (const name of VT_VARS) root.style.removeProperty(name);
}

/**
 * Runs `apply` inside a themed View Transition. Returns false (without
 * calling `apply`) for the current skin, reduced motion or browsers without
 * View Transitions. The caller commits those changes directly.
 */
export function startThemeTransition(
  next: "anthropic" | "moonshot",
  origin: Point | undefined,
  apply: () => void,
): boolean {
  const root = document.documentElement;
  const tier = root.dataset.motionTier;
  // Even a no-op or reduced-motion switch supersedes a pending update callback.
  if (active) {
    active.skipTransition();
    reset(root);
  }
  if (root.dataset.theme === next || tier === "still" || !document.startViewTransition)
    return false;

  const w = window.innerWidth;
  const h = window.innerHeight;
  const x = origin?.x ?? w / 2;
  const y = origin?.y ?? h / 2;
  root.style.setProperty("--vt-x", `${x}px`);
  root.style.setProperty("--vt-y", `${y}px`);
  root.style.setProperty("--vt-r", `${revealRadius(x, y, w, h)}px`);
  root.dataset.vt = next === "moonshot" ? "eclipse" : "ink";
  const withEdge = tier === "immersive";

  try {
    const t = document.startViewTransition(() => {
      if (active !== t) return;
      flushSync(apply);
      if (withEdge) {
        edge = document.createElement("div");
        edge.className = "vt-edge";
        edge.setAttribute("aria-hidden", "true");
        document.body.appendChild(edge);
      }
    });
    active = t;
    t.ready.catch(() => {});
    const cleanup = () => {
      if (active === t) reset(root);
    };
    void t.finished.then(cleanup, cleanup);
    return true;
  } catch {
    reset(root);
    return false;
  }
}
