import { useSyncExternalStore } from "react";
import { getGlassEngine } from "@/components/liquid-glass/engine";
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

// 上游引擎按页面共享并记住 WebGL2 检测结果。仅在有活动控件时初始化，避免渲染期间创建上下文。
let supported = false;
function subscribeGlass(listener: () => void) {
  const check = () => {
    if (glassMotion) supported = !!getGlassEngine();
  };
  const unsubscribe = subscribe(() => {
    check();
    listener();
  });
  check();
  return unsubscribe;
}

export function useGlassMotion(active = true) {
  return useSyncExternalStore(
    active ? subscribeGlass : subscribe,
    () => active && glassMotion && supported,
    () => false,
  );
}
