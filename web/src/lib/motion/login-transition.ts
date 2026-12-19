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
  href,
  colors,
  navigate,
}: {
  control: Element | null;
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
        colors,
        bare: true,
        replace: false,
        tune: HANDOFF_SWEEP_TUNE,
        work: Promise.resolve(),
        change,
      });
      if (!started) change();
    });
  });
}
