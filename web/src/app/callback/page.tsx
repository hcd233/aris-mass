"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { useAuth } from "@/lib/auth-context";
import { DASHBOARD_HOME_PATH } from "@/lib/nav";
import { LOGIN_PATH, withBasePath } from "@/lib/routes";
import { useT } from "@/lib/i18n";
import { resolveCallbackEntry } from "@/lib/motion/login-flow";
import { useLoginCompletion } from "@/components/auth/use-login-completion";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { PreferenceControls } from "@/components/preference-controls";
import { LoginComplete } from "@/components/auth/login-complete";
import { LoginHandoffCover } from "@/components/auth/login-handoff";
import { useArrivalReveal } from "@/components/auth/use-arrival-reveal";

export default function CallbackPage() {
  const { isLoading, accessToken, user } = useAuth();
  const router = useRouter();
  const { coverVisible } = useArrivalReveal();
  const t = useT();
  const { hasCallback, completed, error, retry } = useLoginCompletion();
  const entry = resolveCallbackEntry({
    hasParams: hasCallback,
    isLoading,
    authenticated: !!(accessToken && user),
  });
  const displayError = error ?? (entry === "error" ? t("callback.missing_params") : null);

  useEffect(() => {
    if (entry === "redirect") router.replace(DASHBOARD_HOME_PATH);
  }, [entry, router]);

  if (completed) {
    return (
      <>
        <LoginComplete />
        {coverVisible && <LoginHandoffCover />}
      </>
    );
  }

  if (displayError) {
    return (
      <>
        <div className="page-surface flex min-h-dvh items-center justify-center bg-background px-4">
          <PreferenceControls className="fixed top-4 right-4 z-20" />
          <div className="animate-scale-in w-full max-w-sm rounded-xl border border-border bg-card p-8 text-center">
            <h1 className="font-display text-2xl font-semibold text-destructive">
              {t("callback.login_failed")}
            </h1>
            <p className="mt-3 text-sm text-muted-foreground">{displayError}</p>
            {retry && (
              <Button className="mt-4 w-full" onClick={retry}>
                {t("common.retry")}
              </Button>
            )}
            <a
              href={withBasePath(LOGIN_PATH)}
              className="mt-6 inline-block text-sm font-medium text-primary hover:text-[var(--primary-hover)] transition-colors"
            >
              {t("callback.back_to_login")}
            </a>
          </div>
        </div>
        {coverVisible && <LoginHandoffCover />}
      </>
    );
  }

  return (
    <>
      <div className="page-surface flex min-h-dvh items-center justify-center bg-background">
        <PreferenceControls className="fixed top-4 right-4 z-20" />
        <div className="animate-rise text-center">
          <Spinner className="mx-auto mb-4 size-6 text-muted-foreground" />
          <p className="font-display text-xl font-semibold text-foreground">
            {t("callback.completing")}
          </p>
          <p className="mt-2 text-sm text-muted-foreground">{t("callback.please_wait")}</p>
        </div>
      </div>
      {coverVisible && <LoginHandoffCover />}
    </>
  );
}
