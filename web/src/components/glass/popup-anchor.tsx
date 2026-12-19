"use client";

import { useLayoutEffect } from "react";
import {
  GlassPopupAnchor,
  useGlassPopup,
  type GlassPopup,
  type GlassPopupOpening,
} from "@/components/liquid-glass/glass-popup";

// 只在异步入口调用上游 hook。更换主题时，触发器和弹层里的控件都不需要重新挂载。
export function PopupAnchor({
  opening,
  connect,
}: {
  opening: GlassPopupOpening;
  connect: (popup: GlassPopup | null) => void;
}) {
  const popup = useGlassPopup({ opening, tempo: "quick" });
  useLayoutEffect(() => {
    connect(popup);
    return () => connect(null);
  }, [connect, popup]);
  return <GlassPopupAnchor popup={popup} />;
}
