import { flushSync } from "react-dom";
import { sweepFrom, sweepPage } from "@/components/liquid-glass/glass-sweep";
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
  let finished = false;
  const finish = () => {
    if (finished) return;
    finished = true;
    clearTimeout(timer);
    observer.disconnect();
    navigate();
  };

  const started = sweepPage({
    ...sweepFrom(control, "center"),
    colors,
    bare: true,
    replace: true,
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
}

export function playArrivalSweep({
  colors,
  change,
}: {
  colors: readonly string[];
  change: () => void;
}): void {
  const started = sweepPage({
    from: "top",
    at: { x: window.innerWidth / 2, y: 0 },
    colors,
    bare: true,
    replace: true,
    tune: HANDOFF_SWEEP_TUNE,
    work: Promise.resolve(),
    change: () => {
      flushSync(change);
    },
  });
  if (!started) change();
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
  let release: () => void = () => {};
  const result = new Promise<void>((resolve) => {
    release = resolve;
  });
  const change = () => {
    const commit = waitForRouteCommit(href);
    navigate();
    void commit.then(() => release());
    return commit;
  };
  if (control) {
    const started = sweepPage({
      ...sweepFrom(control, "center"),
      colors,
      bare: true,
      replace: true,
      tune: HANDOFF_SWEEP_TUNE,
      work: Promise.resolve(),
      change,
    });
    if (started) return result;
  }
  const commit = waitForRouteCommit(href);
  navigate();
  void commit.then(() => release());
  return commit;
}
