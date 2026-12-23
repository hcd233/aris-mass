import { flushSync } from "react-dom";
import { withSweep } from "./sweep-loader";
import { waitForRouteCommit } from "./route-sweep";

export const HANDOFF_SWEEP_TUNE = {
  gather: 80,
  hold: 0.2,
  strike: 0.8,
  snap: 260,
  release: 160,
  run: 520,
  letGo: 120,
  wave: {
    anticipation: 0.12,
    travel: 0.9,
    linger: 0,
    rimFade: 0.3,
    hairlineLinger: 0.06,
    hairlineFade: 0.25,
    particleLife: 0.5,
  },
};

export const HANDOFF_FALLBACK_MS = 900;

// 拖动已带动页面，松手后直接从指尖展开，避免再次蓄力或让整条轨道悬在新页面上。
const SLIDE_SWEEP_TUNE = {
  gather: 36,
  hold: 0.16,
  strike: 0.24,
  snap: 150,
  letGo: 180,
  wave: {
    anticipation: 0,
    travel: 1.2,
    linger: 0,
    rimFade: 0.55,
    hairlineLinger: 0.04,
    hairlineFade: 0.5,
    strength: 0.26,
    rimStrength: 0.3,
    hairlineOpacity: 0.4,
    particleCount: 0,
    particleLife: 0,
  },
};

export function playHandoffSweep({
  control,
  colors,
  onCover,
  onStarted,
  navigate,
}: {
  control: Element;
  colors: readonly string[];
  onCover: () => void;
  onStarted?: () => void;
  navigate: () => void;
}): void {
  withSweep((sweep) => {
    let finished = false;
    const finish = () => {
      if (finished) return;
      finished = true;
      clearTimeout(timer);
      observer.disconnect();
      navigate();
    };

    const started = sweep?.sweepPage({
      ...sweep.sweepFrom(control, "center"),
      colors,
      bare: true,
      replace: false,
      tune: HANDOFF_SWEEP_TUNE,
      work: Promise.resolve(),
      change: () => {
        flushSync(onCover);
      },
    });

    if (!started) {
      navigate();
      return;
    }

    onStarted?.();
    const root = document.documentElement;
    let seen = root.hasAttribute("data-sweep");
    const observer = new MutationObserver(() => {
      if (root.hasAttribute("data-sweep")) {
        seen = true;
        return;
      }
      if (seen) finish();
    });
    observer.observe(root, { attributes: true, attributeFilter: ["data-sweep"] });
    const timer = setTimeout(finish, HANDOFF_FALLBACK_MS);
  });
}

export function playArrivalSweep({
  colors,
  change,
}: {
  colors: readonly string[];
  change: () => void;
}): void {
  withSweep((sweep) => {
    const started = sweep?.sweepPage({
      from: "top",
      at: { x: window.innerWidth / 2, y: 0 },
      colors,
      bare: true,
      replace: false,
      tune: HANDOFF_SWEEP_TUNE,
      work: Promise.resolve(),
      change: () => {
        flushSync(change);
      },
    });
    if (!started) change();
  });
}

export function navigateWithSweep({
  control,
  slide = false,
  href,
  colors,
  navigate,
}: {
  control: Element | null;
  slide?: boolean;
  href: string;
  colors: readonly string[];
  navigate: () => void;
}): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    const change = () => {
      const commit = waitForRouteCommit(href);
      try {
        navigate();
        resolve(commit);
      } catch (error) {
        reject(error);
      }
      return commit;
    };
    if (!control) {
      change();
      return;
    }
    withSweep((sweep) => {
      const started = sweep?.sweepPage({
        ...sweep.sweepFrom(control, "center"),
        ...(slide && { under: null }),
        colors,
        bare: true,
        replace: false,
        tune: slide ? SLIDE_SWEEP_TUNE : HANDOFF_SWEEP_TUNE,
        work: Promise.resolve(),
        change,
      });
      if (started) return;
      // 渲染器不可用时用原生交叉淡入。禁用动效或已有转场时直接导航。
      if (
        slide &&
        sweep &&
        !document.hidden &&
        typeof document.startViewTransition === "function" &&
        !document.documentElement.hasAttribute("data-sweep")
      ) {
        document.startViewTransition(change);
      } else change();
    });
  });
}
