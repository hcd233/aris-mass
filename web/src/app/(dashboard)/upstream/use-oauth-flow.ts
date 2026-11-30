"use client";

import { useRef, useState } from "react";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import { useI18n } from "@/lib/i18n";
import type { UpstreamEndpointItem } from "@/lib/types";
import { emptyOAuthAuthorizeForm, type OAuthAuthorizeForm } from "./oauth-form";

type OAuthProvider = "anthropic" | "openai";

/**
 * 订阅账号 OAuth 授权流程（与 API Key 表单并存：mode 为 null 表示走原表单）。
 *
 * 只管授权链接、授权页窗口与表单状态；绑定 / 重新授权的提交、端点弹窗开关由页面负责。
 */
export function useOAuthFlow() {
  const { t } = useI18n();
  const [mode, setMode] = useState<"create" | "reauth" | null>(null);
  const [form, setForm] = useState<OAuthAuthorizeForm>(emptyOAuthAuthorizeForm);
  const [authorizeURL, setAuthorizeURL] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [reauthTarget, setReauthTarget] = useState<UpstreamEndpointItem | null>(null);
  // 每次发起授权自增；旧流程的响应回来时据此丢弃，避免把上一个 provider 的
  // state 写进当前表单（provider 与 state 错配会让兑换必然失败）。
  const flowRef = useRef(0);
  const authWindowRef = useRef<Window | null>(null);

  /** 关闭上一次授权打开的标签页（若有） */
  const closeAuthWindow = () => {
    authWindowRef.current?.close();
    authWindowRef.current = null;
  };

  const reset = () => {
    // 作废在途请求并关掉可能已打开的授权页，避免关掉弹窗后后台仍在写 state / 导航
    flowRef.current += 1;
    closeAuthWindow();
    setBusy(false);
    setMode(null);
    setForm(emptyOAuthAuthorizeForm);
    setAuthorizeURL(null);
    setReauthTarget(null);
  };

  /** 发起授权：取链接、新窗口打开、记录 state（flow 由服务端保存） */
  const start = async (provider: OAuthProvider) => {
    const flow = ++flowRef.current;
    closeAuthWindow();
    setBusy(true);
    // 弹窗必须在用户手势内同步打开：await 之后 window.open 会被浏览器拦截。
    // 先开空白页再导航；noopener 会让 open 返回 null，所以改为事后清 opener。
    const authWindow = window.open("about:blank", "_blank");
    authWindowRef.current = authWindow;
    if (authWindow) authWindow.opener = null;
    try {
      const rsp = await api.authorizeOAuthEndpoint(provider);
      // 期间切换了 provider / 关闭了弹窗：丢弃本次结果，避免 state 与 provider 错配
      if (flow !== flowRef.current) {
        authWindow?.close();
        return;
      }
      setAuthorizeURL(rsp.authorizeURL);
      setForm((f) => ({ ...f, provider, state: rsp.state, code: "" }));
      if (authWindow) {
        authWindow.location.href = rsp.authorizeURL;
      }
    } catch (err) {
      if (flow !== flowRef.current) {
        authWindow?.close();
        return;
      }
      authWindow?.close();
      showErrorToast(err, { title: t("oauth.authorize_error") });
    } finally {
      if (flow === flowRef.current) setBusy(false);
    }
  };

  /** 新建端点时切回 API Key 表单 */
  const switchToAPIKey = () => {
    setMode(null);
    setAuthorizeURL(null);
  };

  /** 新建端点时选择订阅账号：立即发起授权 */
  const beginCreate = (provider: OAuthProvider) => {
    setForm({ ...emptyOAuthAuthorizeForm, provider });
    setMode("create");
    setAuthorizeURL(null);
    void start(provider);
  };

  /** 凭据失效后重新授权既有端点 */
  const beginReauth = (ep: UpstreamEndpointItem) => {
    const provider: OAuthProvider = ep.authType === "oauth_openai" ? "openai" : "anthropic";
    setReauthTarget(ep);
    setMode("reauth");
    setForm({ ...emptyOAuthAuthorizeForm, provider });
    setAuthorizeURL(null);
    void start(provider);
  };

  return {
    mode,
    form,
    setForm,
    authorizeURL,
    busy,
    reauthTarget,
    reset,
    start,
    switchToAPIKey,
    beginCreate,
    beginReauth,
  };
}
