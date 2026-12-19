import { useSyncExternalStore } from "react";
import { canRenderGlass, isMotionTier, resolveMotionTier, type MotionTier } from "./tier";

/* DOM-backed Motion Tier store. <html data-motion-tier> (written before first
 * paint by MOTION_TIER_INIT_SCRIPT) is the source of truth: CSS reads the
 * attribute directly, React reads it through useMotionTier(). */

const SERVER_TIER: MotionTier = "lite";
const listeners = new Set<() => void>();
let signalsBound = false;
let glassMotion = false;

function readTier(): MotionTier {
  const v = document.documentElement.dataset.motionTier;
  return isMotionTier(v) ? v : SERVER_TIER;
}

function bindMotionSignals(): void {
  if (signalsBound) return;
  signalsBound = true;
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
  const coarse = window.matchMedia("(pointer: coarse)");
  const solid = window.matchMedia(
    "(forced-colors: active), (prefers-reduced-transparency: reduce)",
  );
  const device = navigator as Navigator & {
    connection?: EventTarget & { saveData?: boolean };
    deviceMemory?: number;
  };

  // 重新读取全部信号，解除一项限制时仍需服从其他限制。
  const update = () => {
    const signals = {
      reducedMotion: reduced.matches,
      saveData: !!device.connection?.saveData,
      coarsePointer: coarse.matches,
      deviceMemory: device.deviceMemory,
      hardwareConcurrency: device.hardwareConcurrency,
    };
    const next = resolveMotionTier(signals);
    const glass = !solid.matches && canRenderGlass(next, signals);
    const root = document.documentElement;
    // 触控设备切换省流量时档位不变，局部交互仍需更新。
    if (root.dataset.motionTier === next && glass === glassMotion) return;
    glassMotion = glass;
    root.dataset.motionTier = next;
    for (const listener of listeners) listener();
  };
  reduced.addEventListener("change", update);
  coarse.addEventListener("change", update);
  solid.addEventListener("change", update);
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

export function isGlassMotionAllowed() {
  return glassMotion;
}

// 这里只订阅设备和无障碍信号，渲染器由实际使用它的控件按需加载。
export function useGlassMotion() {
  return useSyncExternalStore(subscribe, isGlassMotionAllowed, () => false);
}
