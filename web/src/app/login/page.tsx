"use client";

import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
} from "react";
import { AlertCircle, ShieldCheck } from "lucide-react";
import { useAuth } from "@/lib/auth-context";
import { DASHBOARD_HOME_URL } from "@/lib/nav";
import { useT } from "@/lib/i18n";
import { api } from "@/lib/api-client";
import { openLoginPopup } from "@/lib/login-popup";
import { RequestTrace } from "@/components/request-trace";
import { showErrorToast } from "@/lib/api-error-handler";
import { useLoginCompletion } from "@/components/auth/use-login-completion";
import { consumeLoginHandoff, markLoginHandoff } from "@/lib/motion/login-flow";
import { loadSweep } from "@/lib/motion/sweep-loader";
import { playHandoffSweep } from "@/lib/motion/login-transition";
import { sweepColorsForTheme } from "@/lib/motion/sweep-palette";
import { useTheme } from "@/lib/theme";
import type { OAuth2Provider } from "@/lib/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useGlassButton } from "@/components/glass/use-glass-button";
import { PreferenceControls } from "@/components/preference-controls";
import { ProviderIcon } from "@/components/provider-icon";
import { SplitText } from "@/components/motion/split-text";
import { LoginProgress } from "@/components/auth/login-progress";
import { LoginHandoffCover, LoginWindow } from "@/components/auth/login-handoff";
import { useArrivalReveal } from "@/components/auth/use-arrival-reveal";

/* Runs during HTML parsing, before the first animated frame: marks repeat
 * visits in this browser session so the choreography plays at 40% length
 * (html[data-login-seen] .login-stage → --login-pace: 0.4). */
const LOGIN_SEEN_SCRIPT =
  "(function(){try{var k='motion.login.seen';if(sessionStorage.getItem(k))" +
  "document.documentElement.dataset.loginSeen='1';sessionStorage.setItem(k,'1');}catch(e){}})();";

function LoginButton({
  children,
  ...props
}: ComponentProps<typeof Button> & { children: ReactNode }) {
  const { glass, ref } = useGlassButton<HTMLButtonElement>();
  return (
    <Button {...props} ref={ref} data-glass-host={glass ? "" : undefined}>
      {glass && <glass.GlassLayer material={props.variant === "ghost" ? "clear" : "tinted"} />}
      {children}
    </Button>
  );
}

export default function LoginPage() {
  const { login, accessToken, user } = useAuth();
  const { theme } = useTheme();
  const { coverVisible } = useArrivalReveal();
  const { hasCallback, completed, processing, error, traceId, retry, demoLogin, completeOAuth } =
    useLoginCompletion();
  const [demoAvailable, setDemoAvailable] = useState(false);
  const [formExited, setFormExited] = useState(false);
  const [authorization, setAuthorization] = useState<{
    provider: OAuth2Provider;
    popup: boolean;
    popupBody?: HTMLElement;
    open: boolean;
  }>();
  const pending = authorization?.open ? authorization.provider : null;
  const popup = useRef<ReturnType<typeof openLoginPopup>>(null);
  const [leaving, setLeaving] = useState<OAuth2Provider | null>(null);
  const attempt = useRef(0);
  const t = useT();
  const showProgress = processing || completed;
  const exitForm = showProgress && !hasCallback && !formExited;

  const invalidate = useCallback(() => {
    attempt.current++;
    popup.current?.close();
    popup.current = null;
  }, []);

  useEffect(() => {
    const reset = (event: PageTransitionEvent) => {
      if (!event.persisted) return;
      invalidate();
      setAuthorization(undefined);
      setLeaving(null);
      consumeLoginHandoff();
    };
    window.addEventListener("pageshow", reset);
    return () => {
      invalidate();
      window.removeEventListener("pageshow", reset);
    };
  }, [invalidate]);

  const closeWindow = (cancel = true) => {
    if (cancel) invalidate();
    setAuthorization((current) => current && { ...current, open: false, popupBody: undefined });
  };

  const startOAuth = async (provider: OAuth2Provider, control: HTMLElement) => {
    if (pending || processing) return;
    invalidate();
    const id = attempt.current;
    popup.current = openLoginPopup(
      t(provider === "github" ? "auth.login_github" : "auth.login_google"),
      (callback) => {
        if (id !== attempt.current) return;
        // 隔离的授权页也会报告 closed。此时只收起面板，直到下一次操作仍接收本次回调。
        closeWindow(!!callback);
        if (callback) completeOAuth(callback);
      },
    );
    setAuthorization({
      provider,
      popup: !!popup.current,
      popupBody: popup.current?.body,
      open: true,
    });
    void loadSweep();
    let target: URL;
    try {
      const url = await login(provider);
      if (id !== attempt.current) return;
      target = new URL(url || "", location.href);
      if (!url || !["https:", "http:"].includes(target.protocol)) throw new TypeError();
    } catch (err) {
      if (id !== attempt.current) return;
      closeWindow();
      showErrorToast(err, { description: t("login.failed") });
      return;
    }
    if (popup.current) {
      popup.current.navigate(target);
      return;
    }
    playHandoffSweep({
      control,
      colors: sweepColorsForTheme(theme),
      onCover: () => {
        if (id === attempt.current) setLeaving(provider);
      },
      onStarted: () => {
        if (id === attempt.current) markLoginHandoff();
      },
      navigate: () => {
        if (id === attempt.current) window.location.href = target.href;
      },
    });
  };

  useEffect(() => {
    // demo 入口显隐：开关开启且已配置 demo 账户时展示按钮
    api
      .getDemoStatus()
      .then((rsp) => {
        setDemoAvailable(rsp.loginEnabled && rsp.demoUserExists);
      })
      .catch(() => setDemoAvailable(false));
  }, []);

  useEffect(() => {
    if (!hasCallback && !processing && !completed && !pending && !error && accessToken && user) {
      window.location.href = DASHBOARD_HOME_URL;
    }
  }, [accessToken, user, hasCallback, processing, completed, pending, error]);

  const form = (
    <div
      inert={exitForm}
      data-login-exit={exitForm ? "" : undefined}
      className="login-stage page-surface relative grid min-h-dvh grid-cols-1 bg-background lg:grid-cols-[1fr_minmax(420px,37%)]"
    >
      <script dangerouslySetInnerHTML={{ __html: LOGIN_SEEN_SCRIPT }} />

      {/* 页头控件：登录页自带主题/语言切换，不再挂左下角悬浮球 */}
      <PreferenceControls className="absolute right-5 top-5 z-20 sm:right-8 sm:top-6" />

      {/* 左：产品世界（纸 / 虚空） */}
      <div className="relative flex flex-col px-7 pb-2 pt-5 sm:px-12 lg:px-[clamp(3rem,6vw,5.5rem)] lg:py-10">
        <header className="flex items-center gap-3">
          <span className="login-mark flex size-9 items-center justify-center rounded-[0.6rem] bg-primary font-display text-base font-semibold text-primary-foreground">
            A
          </span>
          <span className="font-display text-[1.05rem] font-semibold tracking-tight text-foreground">
            {t("auth.login_title")}
          </span>
        </header>

        <div className="mt-10 lg:my-auto lg:py-10">
          <h1 className="login-title font-display text-[clamp(3.5rem,9.2vw,8.75rem)] font-semibold leading-[0.84] tracking-[-0.035em] text-foreground moonshot:[text-shadow:0_0_70px_rgb(255_255_255/0.14)]">
            <span className="block">
              <SplitText text="Aris" />
            </span>
            <span className="block">
              <SplitText text="MaaS" />
            </span>
          </h1>
          <p className="login-at login-at-3 mt-6 max-w-[24rem] text-base leading-[1.8] text-balance text-muted-foreground lg:mt-8 lg:text-lg">
            {t("auth.login_subtitle")}
          </p>
        </div>
      </div>

      {/* 右：门页 + 表单 */}
      <div className="relative flex items-center justify-center rounded-t-[1.75rem] border-t border-border bg-card px-6 pb-12 pt-10 sm:px-10 lg:rounded-l-[2rem] lg:rounded-tr-none lg:border-l lg:border-t-0 lg:px-10 lg:py-16 lg:shadow-[-28px_0_60px_-42px_color-mix(in_oklab,var(--foreground)_50%,transparent)] xl:px-14 moonshot:lg:border-white/[0.1] moonshot:lg:shadow-[inset_1px_0_0_rgb(255_255_255/0.08)]">
        <div className="w-full max-w-[360px]">
          <div>
            <h2 className="font-display text-4xl font-semibold leading-[1.1] tracking-[-0.02em] text-foreground">
              {t("login.welcome_back")}
            </h2>
            <p className="mt-3 text-base text-muted-foreground">{t("login.sign_in")}</p>
          </div>

          {error && (
            <Alert variant="destructive" className="animate-fade mt-6">
              <AlertCircle />
              <AlertDescription>
                {error}
                <RequestTrace traceId={traceId} />
                {retry && (
                  <Button
                    disabled={!!pending}
                    onClick={() => {
                      invalidate();
                      retry();
                    }}
                  >
                    {t("common.retry")}
                  </Button>
                )}
              </AlertDescription>
            </Alert>
          )}

          <div className="mt-9 flex flex-col gap-2.5">
            <LoginButton
              size="lg"
              className="relative h-12 w-full justify-center gap-2.5 rounded-xl bg-foreground text-background hover:bg-foreground/90"
              disabled={!!pending}
              data-pending={pending === "github" ? "" : undefined}
              aria-busy={pending === "github"}
              onClick={(event) => void startOAuth("github", event.currentTarget)}
            >
              <ProviderIcon protocol="github" size={18} className="size-[18px]" />
              {t("auth.login_github")}
            </LoginButton>
            <LoginButton
              size="lg"
              variant="secondary"
              className="relative h-12 w-full justify-center gap-2.5 rounded-xl"
              disabled={!!pending}
              data-pending={pending === "google" ? "" : undefined}
              aria-busy={pending === "google"}
              onClick={(event) => void startOAuth("google", event.currentTarget)}
            >
              <ProviderIcon protocol="google" size={18} className="size-[18px]" />
              {t("auth.login_google")}
            </LoginButton>
            {demoAvailable && (
              <>
                <div aria-hidden="true" className="my-5 flex items-center gap-4">
                  <span className="h-px flex-1 bg-border" />
                  <span className="text-xs text-muted-foreground">{t("login.demo_or")}</span>
                  <span className="h-px flex-1 bg-border" />
                </div>
                <LoginButton
                  variant="ghost"
                  className="h-11 w-full justify-center text-muted-foreground hover:text-foreground"
                  disabled={!!pending}
                  onClick={() => {
                    invalidate();
                    demoLogin();
                  }}
                >
                  {t("login.demo_continue")}
                </LoginButton>
              </>
            )}
          </div>

          <p className="login-at login-at-5 mt-10 flex items-center justify-center gap-2 text-xs text-muted-foreground">
            <ShieldCheck className="size-3.5" aria-hidden="true" />
            {t("login.secure_access")}
          </p>
        </div>
      </div>
    </div>
  );

  return (
    <>
      {(!showProgress || exitForm) && form}
      {showProgress && (
        <LoginProgress
          completed={completed}
          onEnteredChange={hasCallback ? undefined : setFormExited}
        />
      )}
      {authorization && (
        <LoginWindow
          {...authorization}
          open={authorization.open && !leaving}
          onCancel={closeWindow}
        />
      )}
      {(coverVisible || leaving) && <LoginHandoffCover provider={leaving ?? undefined} />}
    </>
  );
}
