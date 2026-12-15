"use client";

import { useCallback, useEffect, type MouseEvent } from "react";
import { useRouter } from "next/navigation";
import { useTheme } from "@/lib/theme";
import { isModifiedClick } from "./login-flow";
import { navigateWithSweep } from "./login-transition";
import { sweepColorsForTheme } from "./sweep-palette";

export function useSweepLink(href: string) {
  const router = useRouter();
  const { theme } = useTheme();

  useEffect(() => {
    router.prefetch(href);
  }, [href, router]);

  return useCallback(
    (event: MouseEvent<HTMLAnchorElement>) => {
      if (event.defaultPrevented || isModifiedClick(event)) return;
      event.preventDefault();
      const control = event.currentTarget;
      void navigateWithSweep({
        control,
        href,
        colors: sweepColorsForTheme(theme),
        navigate: () => router.push(href),
      });
    },
    [href, router, theme],
  );
}
