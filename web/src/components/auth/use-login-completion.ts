"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { parseError } from "@/lib/api-errors";
import { api } from "@/lib/api-client";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import { cleanAuthUrl } from "@/lib/motion/login-flow";
import { returnToLoginPage } from "@/lib/login-popup";
import { readOAuthCallback, type OAuthCallback } from "@/lib/oauth";

type Phase = "idle" | "processing" | "completed" | "retry" | "failed";
type Tokens = { accessToken?: string; refreshToken?: string };

export function useLoginCompletion() {
  const {
    handleCallback,
    retryUser,
    user,
    accessToken,
    profileTraceId,
    sessionVersion,
    isLoading,
  } = useAuth();
  const t = useT();
  // URL 清理后仍按最初的回调处理，避免切换语言或凭据更新触发旧账号跳转。
  const [callback] = useState(() =>
    readOAuthCallback(typeof window === "undefined" ? "" : window.location.search),
  );
  const [phase, setPhase] = useState<Phase>("idle");
  const [errorKey, setErrorKey] = useState("");
  const [traceId, setTraceId] = useState<string>();
  const started = useRef(false);

  const finish = useCallback(
    async (exchange?: () => Promise<Tokens>) => {
      setPhase("processing");
      setErrorKey("");
      setTraceId(undefined);
      try {
        let ready: boolean;
        if (exchange) {
          const { accessToken, refreshToken } = await exchange();
          if (!accessToken || !refreshToken) {
            setErrorKey("callback.no_tokens");
            setPhase("failed");
            return;
          }
          // 授权码已经消费，后续仅重试资料查询。
          history.replaceState(
            history.state,
            "",
            cleanAuthUrl(window.location.pathname, window.location.search),
          );
          ready = await handleCallback(accessToken, refreshToken);
        } else {
          ready = await retryUser();
        }
        setPhase(ready ? "completed" : "retry");
      } catch (err) {
        setTraceId(parseError(err).traceId);
        setErrorKey("login.failed");
        setPhase("failed");
      }
    },
    [handleCallback, retryUser],
  );

  const completeOAuth = useCallback(
    (result: OAuthCallback) => {
      if (result.kind === "exchange") {
        void finish(() => api.oauth2Callback(result.body));
        return;
      }
      setTraceId(undefined);
      setErrorKey(
        result.kind === "invalid"
          ? "callback.invalid_state"
          : result.kind === "denied"
            ? "callback.login_failed"
            : "callback.missing_params",
      );
      setPhase("failed");
    },
    [finish],
  );

  useEffect(() => {
    if (started.current || callback.kind === "none") return;
    started.current = true;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- 挂载后一次性处理回调
    if (!returnToLoginPage()) completeOAuth(callback);
  }, [callback, completeOAuth]);

  // 跨标签复核保留原用户以恢复草稿，只有已确认的身份才能交给滑块。
  const rechecking = phase === "completed" && isLoading;
  const completed =
    phase === "completed" && !isLoading && sessionVersion !== null && !!(user && accessToken);
  const profileFailed = phase === "retry" || (phase === "completed" && !rechecking && !completed);
  return {
    hasCallback: callback.kind !== "none",
    processing: phase === "processing" || rechecking,
    completeOAuth,
    completed,
    traceId: profileFailed ? profileTraceId : traceId,
    error: profileFailed
      ? t(accessToken ? "login.profile_failed" : "auth.session_expired")
      : errorKey
        ? t(errorKey)
        : null,
    retry: profileFailed && accessToken ? () => void finish() : null,
    demoLogin: () => void finish(() => api.demoLogin()),
  };
}
