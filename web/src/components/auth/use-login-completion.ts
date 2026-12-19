"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "@/lib/api-client";
import { useAuth } from "@/lib/auth-context";
import { useT } from "@/lib/i18n";
import { cleanAuthUrl } from "@/lib/motion/login-flow";
import { readOAuthCallback } from "@/lib/oauth";

type Phase = "idle" | "processing" | "completed" | "retry" | "failed";
type Tokens = { accessToken?: string; refreshToken?: string };

export function useLoginCompletion() {
  const { handleCallback, retryUser, user, accessToken } = useAuth();
  const t = useT();
  // URL 清理后仍按最初的回调处理，避免切换语言或凭据更新触发旧账号跳转。
  const [callback] = useState(() =>
    readOAuthCallback(typeof window === "undefined" ? "" : window.location.search),
  );
  const [phase, setPhase] = useState<Phase>("idle");
  const [errorKey, setErrorKey] = useState("");
  const started = useRef(false);

  const finish = useCallback(
    async (exchange?: () => Promise<Tokens>) => {
      setPhase("processing");
      setErrorKey("");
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
      } catch {
        setErrorKey("login.failed");
        setPhase("failed");
      }
    },
    [handleCallback, retryUser],
  );

  useEffect(() => {
    if (started.current || callback.kind === "none") return;
    started.current = true;
    if (callback.kind === "exchange") {
      // eslint-disable-next-line react-hooks/set-state-in-effect -- 挂载后一次性兑换授权码
      void finish(() => api.oauth2Callback(callback.body));
    } else {
      setErrorKey(
        callback.kind === "invalid"
          ? "callback.invalid_state"
          : callback.kind === "denied"
            ? "callback.login_failed"
            : "callback.missing_params",
      );
      setPhase("failed");
    }
  }, [callback, finish]);

  const completed = phase === "completed" && !!(user && accessToken);
  const profileFailed = phase === "retry" || (phase === "completed" && !completed);
  return {
    hasCallback: callback.kind !== "none",
    processing: phase === "processing",
    completed,
    error: profileFailed
      ? t(accessToken ? "login.profile_failed" : "auth.session_expired")
      : errorKey
        ? t(errorKey)
        : null,
    retry: profileFailed && accessToken ? () => void finish() : null,
    demoLogin: () => void finish(() => api.demoLogin()),
  };
}
