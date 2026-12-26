"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Check } from "lucide-react";
import { useRouter } from "next/navigation";
import { PreferenceControls } from "@/components/preference-controls";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import { navigateWithSweep } from "@/lib/motion/login-transition";
import { sweepColorsForTheme } from "@/lib/motion/sweep-palette";
import { DASHBOARD_HOME_PATH } from "@/lib/nav";
import { useTheme } from "@/lib/theme";
import { getSessionVersion } from "@/lib/token-store";
import { EnterSlide } from "./enter-slide";

export function LoginProgress({
  completed,
  onEnteredChange,
}: {
  completed: boolean;
  onEnteredChange?: (entered: boolean) => void;
}) {
  const router = useRouter();
  const { user, sessionVersion } = useAuth();
  const t = useT();
  const { theme } = useTheme();
  const rootRef = useRef<HTMLDivElement>(null);
  const [entered, setEntered] = useState(false);
  const ready = completed && entered;

  useEffect(() => {
    // 快速回调也让标记先落稳。仅等待本层入场，不等待子元素的循环动画。
    let active = true;
    const entrance = rootRef.current?.getAnimations?.() ?? [];
    void Promise.allSettled(entrance.map((animation) => animation.finished)).then(() => {
      if (!active) return;
      setEntered(true);
      onEnteredChange?.(true);
    });
    return () => {
      active = false;
      onEnteredChange?.(false);
    };
  }, [onEnteredChange]);

  useEffect(() => {
    if (completed) router.prefetch(DASHBOARD_HOME_PATH);
  }, [completed, router]);

  const confirm = useCallback(() => {
    if (!ready || sessionVersion !== getSessionVersion()) return;
    const slider = rootRef.current?.querySelector<Element>('[role="slider"]') ?? null;
    return navigateWithSweep({
      control: slider,
      slide: true,
      href: DASHBOARD_HOME_PATH,
      colors: sweepColorsForTheme(theme),
      navigate: () => {
        // 转场可能晚于另一标签的凭据变更。
        if (sessionVersion === getSessionVersion()) router.replace(DASHBOARD_HOME_PATH);
      },
    });
  }, [ready, sessionVersion, router, theme]);

  return (
    <div className="page-surface relative flex min-h-dvh items-center justify-center overflow-x-clip px-5 py-20">
      <PreferenceControls className="absolute top-5 right-5 z-20 sm:top-6 sm:right-8" />
      <div
        ref={rootRef}
        data-login-progress=""
        data-from-login={onEnteredChange ? "" : undefined}
        data-login-complete={ready ? "" : undefined}
        className="flex w-full max-w-[360px] flex-col items-center gap-6 text-center"
      >
        <span
          data-login-mark=""
          aria-hidden="true"
          className="relative grid size-14 place-items-center rounded-2xl bg-primary font-display text-3xl font-semibold text-primary-foreground shadow-sm"
        >
          A
          {ready && (
            <span className="absolute -right-1.5 -bottom-1.5 grid size-6 place-items-center rounded-full bg-foreground text-background ring-[3px] ring-background">
              <Check className="size-3.5" strokeWidth={3} />
            </span>
          )}
        </span>
        <div role="status" aria-atomic="true" className="grid w-full items-center">
          <div data-login-wait="" aria-hidden={ready} className="col-start-1 row-start-1">
            <p className="font-display text-2xl font-semibold">{t("callback.completing")}</p>
            <p className="mt-2 text-sm text-muted-foreground">{t("auth.login_title")}</p>
          </div>
          {ready && (
            <div data-login-greeting="" className="col-start-1 row-start-1 min-w-0">
              <h1 className="font-display text-2xl font-semibold">{t("login.welcome_back")}</h1>
              <p className="mt-2 text-sm text-foreground/75 wrap-anywhere">
                {user?.name || t("auth.login_title")}
              </p>
              <span className="sr-only">{t("login.complete_subtitle")}</span>
            </div>
          )}
        </div>
        <div className="relative grid h-12 w-full items-center">
          <span
            data-login-line=""
            aria-hidden="true"
            className="absolute inset-x-0 h-0.5 overflow-hidden rounded-full bg-border"
          />
          {ready && (
            <div data-login-track="" className="relative w-full min-w-0">
              <EnterSlide
                instruction={t("login.slide_enter")}
                pendingLabel={t("login.slide_pending")}
                errorLabel={t("login.slide_error")}
                onConfirm={confirm}
              />
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
