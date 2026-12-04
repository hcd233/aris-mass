"use client";

import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

/** 只对观察器确认仍在视口下方的区块启用入场；已看到的内容不能再被隐藏。 */
export function observeReveal(el: HTMLElement | null) {
  if (!el || typeof IntersectionObserver === "undefined") return;
  const observer = new IntersectionObserver((entries) => {
    for (const entry of entries) {
      if (
        !entry.isIntersecting &&
        entry.rootBounds &&
        entry.boundingClientRect.top >= entry.rootBounds.bottom
      ) {
        el.dataset.reveal = "pending";
      } else {
        el.dataset.reveal = "visible";
        observer.disconnect();
        break;
      }
    }
  });
  observer.observe(el);
  return () => {
    observer.disconnect();
    el.dataset.reveal = "";
  };
}

export function Reveal({
  as: Tag = "div",
  className,
  children,
  id,
}: {
  as?: "div" | "section";
  className?: string;
  children: ReactNode;
  id?: string;
}) {
  return (
    <Tag ref={observeReveal} id={id} data-reveal="" className={cn(className)}>
      {children}
    </Tag>
  );
}
