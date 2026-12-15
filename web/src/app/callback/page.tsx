"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useAuth } from "@/lib/auth-context";
import { DASHBOARD_HOME_PATH } from "@/lib/nav";
import { LOGIN_PATH, withBasePath } from "@/lib/routes";
import { useT } from "@/lib/i18n";
import { api } from "@/lib/api-client";
import { parseOAuthCallbackParams, resolveOAuthPlatform } from "@/lib/oauth";
import { cleanAuthUrl, resolveCallbackEntry } from "@/lib/motion/login-flow";
import { Spinner } from "@/components/ui/spinner";
import { PreferenceControls } from "@/components/preference-controls";
import { LoginComplete } from "@/components/auth/login-complete";
import { LoginHandoffCover } from "@/components/auth/login-handoff";
import { useArrivalReveal } from "@/components/auth/use-arrival-reveal";

export default function CallbackPage() {
  const { handleCallback, isLoading, accessToken, user } = useAuth();
  const router = useRouter();
  const { coverVisible } = useArrivalReveal();
  const t = useT();
  const [error, setError] = useState<string | null>(null);
  const [completed, setCompleted] = useState(false);
  // OAuth code 是一次性的：effect 依赖 t/handleCallback，语言切换或 StrictMode
  // 重跑都会再次兑换并必然失败。用 ref 保证本次挂载只兑换一次。
  const startedRef = useRef(false);
  const [hasParams] = useState(
    () => typeof window !== "undefined" && !!parseOAuthCallbackParams(window.location.search),
  );
  const entry = resolveCallbackEntry({
    hasParams,
    isLoading,
    authenticated: !!(accessToken && user),
  });
  const displayError = error ?? (entry === "error" ? t("callback.missing_params") : null);

  const processCallback = useCallback(async () => {
    const params = parseOAuthCallbackParams(window.location.search);
    if (!params) return;

    const platform = resolveOAuthPlatform(params.state);
    if (!platform) {
      setError(t("callback.invalid_state"));
      return;
    }

    try {
      const data = await api.oauth2Callback({
        platform,
        code: params.code,
        state: params.state,
      });

      if (data.error) {
        setError(data.error.message || t("callback.token_exchange_failed"));
        return;
      }

      if (data.accessToken && data.refreshToken) {
        await handleCallback(data.accessToken, data.refreshToken);
        history.replaceState(
          null,
          "",
          cleanAuthUrl(window.location.pathname, window.location.search),
        );
        setCompleted(true);
      } else {
        setError(t("callback.no_tokens"));
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t("callback.token_exchange_failed"));
    }
  }, [handleCallback, t]);

  useEffect(() => {
    if (startedRef.current) return;
    startedRef.current = true;
    if (!hasParams) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- OAuth 回调兑换必须在挂载后一次性启动，并同步进入错误或完成状态
    void processCallback();
  }, [processCallback, hasParams]);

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
