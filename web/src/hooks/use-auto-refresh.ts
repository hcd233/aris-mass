"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";

export interface AutoRefresh {
  /** 每次重新开始计时自增；倒计时环以它作为 key 重放动画 */
  cycle: number;
  /** 立即刷新并重新开始计时 */
  refreshNow: () => void;
}

function subscribeVisibility(onChange: () => void) {
  document.addEventListener("visibilitychange", onChange);
  return () => document.removeEventListener("visibilitychange", onChange);
}

const isVisible = () => document.visibilityState !== "hidden";
const isVisibleOnServer = () => true;

/**
 * 定时刷新：intervalMs ≤ 0 表示关闭。用 setTimeout 链而非 setInterval，
 * 每轮都从「上一次刷新完成」起算，手动刷新会重置倒计时。标签页隐藏时停表，
 * 回到前台立即刷新一次再继续。
 *
 * onRefresh 返回 Promise 时会等它 settle 再排下一轮，避免慢请求下轮询重叠
 * （重叠会让共享游标错乱、并把后端压力翻倍）。
 */
export function useAutoRefresh(
  intervalMs: number,
  onRefresh: () => void | Promise<void>,
): AutoRefresh {
  const onRefreshRef = useRef(onRefresh);
  useEffect(() => {
    onRefreshRef.current = onRefresh;
  }, [onRefresh]);

  const [cycle, setCycle] = useState(0);
  const [pending, setPending] = useState(false);
  const visible = useSyncExternalStore(subscribeVisibility, isVisible, isVisibleOnServer);
  const enabled = intervalMs > 0;

  const refreshNow = useCallback(() => {
    setCycle((c) => c + 1);
    setPending(true);
    void (async () => {
      try {
        await onRefreshRef.current();
      } catch {
        // 刷新失败由调用方自行处理，这里只负责让出下一轮计时
      } finally {
        setPending(false);
      }
    })();
  }, []);

  useEffect(() => {
    if (!enabled || !visible || pending) return;
    const timer = window.setTimeout(refreshNow, intervalMs);
    return () => window.clearTimeout(timer);
  }, [enabled, visible, pending, intervalMs, cycle, refreshNow]);

  const wasVisible = useRef(visible);
  useEffect(() => {
    // 从后台回到前台：数据可能已过期很久，先补一次再恢复计时
    if (enabled && visible && !wasVisible.current) refreshNow();
    wasVisible.current = visible;
  }, [enabled, visible, refreshNow]);

  return { cycle, refreshNow };
}
