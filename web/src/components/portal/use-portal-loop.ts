"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useMotionTier } from "@/lib/motion/tier-store";
import { shouldRunLoop } from "@/lib/portal-motion";

/**
 * 演示循环：用 setTimeout 链而非 setInterval，每轮重新检查档位与可见性，
 * 切回前台时不会补跑积压的回调。interval 可为函数，按当前状态决定下一拍时长。
 *
 * 返回的 callback ref 挂到演示根节点上：滚出视口（含 200px 余量）时循环停下。
 * 门户是长页，同一时刻只有一两个区块在屏，其余演示不该在后台持续 setState 重渲染。
 * 未挂 ref 时视为始终在屏。
 */
export function usePortalLoop(
  step: () => void,
  interval: number | (() => number),
): (el: Element | null) => (() => void) | undefined {
  const tier = useMotionTier();
  const [onScreen, setOnScreen] = useState(true);
  const stepRef = useRef(step);
  const intervalRef = useRef(interval);

  useEffect(() => {
    stepRef.current = step;
    intervalRef.current = interval;
  });

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const delay = () => {
      const v = intervalRef.current;
      return typeof v === "function" ? v() : v;
    };
    const schedule = () => {
      clearTimeout(timer);
      if (!shouldRunLoop(tier, document.hidden, onScreen)) return;
      timer = setTimeout(() => {
        stepRef.current();
        schedule();
      }, delay());
    };
    schedule();
    document.addEventListener("visibilitychange", schedule);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", schedule);
    };
  }, [tier, onScreen]);

  return useCallback((el: Element | null) => {
    if (!el || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver(([entry]) => setOnScreen(entry.isIntersecting), {
      rootMargin: "200px 0px",
    });
    io.observe(el);
    return () => io.disconnect();
  }, []);
}
