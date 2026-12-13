import { useSyncExternalStore } from "react";
import { isMotionTier, resolveMotionTier, type MotionTier } from "./tier";

/* DOM-backed Motion Tier store. <html data-motion-tier> (written before first
 * paint by MOTION_TIER_INIT_SCRIPT) is the source of truth: CSS reads the
 * attribute directly, React reads it through useMotionTier(). */

const SERVER_TIER: MotionTier = "lite";
const listeners = new Set<() => void>();
let signalsBound = false;

function readTier(): MotionTier {
  const v = document.documentElement.dataset.motionTier;
  return isMotionTier(v) ? v : SERVER_TIER;
}

function bindMotionSignals(): void {
  if (signalsBound) return;
  signalsBound = true;
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
  const coarse = window.matchMedia("(pointer: coarse)");
  const device = navigator as Navigator & {
    connection?: EventTarget & { saveData?: boolean };
    deviceMemory?: number;
  };

  // 重新读取全部信号，解除一项限制时仍需服从其他限制。
  const update = () => {
    const next = resolveMotionTier({
      reducedMotion: reduced.matches,
      saveData: !!device.connection?.saveData,
      coarsePointer: coarse.matches,
      deviceMemory: device.deviceMemory,
      hardwareConcurrency: device.hardwareConcurrency,
    });
    const root = document.documentElement;
    if (root.dataset.motionTier === next) return;
    root.dataset.motionTier = next;
    for (const listener of listeners) listener();
  };
  reduced.addEventListener("change", update);
  coarse.addEventListener("change", update);
  device.connection?.addEventListener?.("change", update);
  update();
}

function subscribe(listener: () => void): () => void {
  bindMotionSignals();
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function useMotionTier(): MotionTier {
  return useSyncExternalStore(subscribe, readTier, () => SERVER_TIER);
}
