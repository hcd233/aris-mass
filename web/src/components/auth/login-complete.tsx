"use client";

import { useCallback, useEffect, useRef } from "react";
import { useRouter } from "next/navigation";
import { pullPage } from "@/components/liquid-glass/glass-sweep";
import { PreferenceControls } from "@/components/preference-controls";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import { navigateWithSweep } from "@/lib/motion/login-transition";
import { sweepColorsForTheme } from "@/lib/motion/sweep-palette";
import { DASHBOARD_HOME_PATH } from "@/lib/nav";
import { useTheme } from "@/lib/theme";
import { EnterSlide } from "./enter-slide";

export function LoginComplete() {
  const router = useRouter();
  const { user } = useAuth();
  const t = useT();
  const { theme } = useTheme();
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    router.prefetch(DASHBOARD_HOME_PATH);
  }, [router]);

  useEffect(() => {
    const slider = rootRef.current?.querySelector<Element>('[role="slider"]');
    if (!slider) return;
    return pullPage(slider);
  }, []);

  const confirm = useCallback(() => {
    const slider = rootRef.current?.querySelector<Element>('[role="slider"]') ?? null;
    return navigateWithSweep({
      control: slider,
      href: DASHBOARD_HOME_PATH,
      colors: sweepColorsForTheme(theme),
      navigate: () => router.replace(DASHBOARD_HOME_PATH),
    });
  }, [router, theme]);

  return (
    <div
      data-login-complete=""
      className="page-surface relative flex min-h-dvh items-center justify-center bg-background px-6"
    >
      <PreferenceControls className="absolute top-5 right-5 z-20 sm:top-6 sm:right-8" />
      <div
        ref={rootRef}
        className="flex w-full max-w-[360px] flex-col items-center gap-5 text-center"
      >
        <span className="flex size-12 items-center justify-center rounded-[0.7rem] bg-primary font-display text-2xl font-semibold text-primary-foreground">
          A
        </span>
        <div>
          <h1 className="font-display text-3xl font-semibold tracking-tight text-foreground">
            {t("login.welcome_back")}
          </h1>
          {user?.name && <p className="mt-2 text-base text-foreground">{user.name}</p>}
          <p className="mt-2 text-sm text-muted-foreground">{t("login.complete_subtitle")}</p>
        </div>
        <div className="mt-2 w-full">
          <EnterSlide
            instruction={t("login.slide_enter")}
            pendingLabel={t("login.slide_pending")}
            errorLabel={t("login.slide_error")}
            onConfirm={confirm}
          />
        </div>
      </div>
    </div>
  );
}
