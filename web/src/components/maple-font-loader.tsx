"use client";

import { useEffect } from "react";

/**
 * 挂载后再按需加载 Maple Mono CN 的 @font-face 声明。
 *
 * 这份 CSS 只有 456 条 unicode-range 分片声明（约 100 KB gzip），静态 import 会被
 * Next 当成阻塞渲染的样式表塞进每个页面的 <head>。改成动态 import 后它落在独立的
 * 带 hash CSS chunk 里，首帧先用 styles/font-fallback.css 的等宽回退字体绘制（宽度
 * 一致、不跳版），声明到达后各分片照常 swap 进来。
 */
export function MapleFontLoader() {
  useEffect(() => {
    void import("@/styles/maple-mono-cn.css");
  }, []);
  return null;
}
