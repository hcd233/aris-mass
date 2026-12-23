import { readOAuthCallback, type OAuthCallback } from "./oauth";

const POPUP_KEY = "login.popup.v1";

// 必须在点击事件中打开窗口。跳转前切断 opener，第三方页面不能操作原页面。
export function openLoginPopup(title: string, onReturn: (callback: OAuthCallback | null) => void) {
  if (!window.matchMedia("(min-width: 768px) and (pointer: fine)").matches) return null;
  let child: Window | null = null;
  let channel: BroadcastChannel | undefined;
  try {
    if (!window.sessionStorage || !window.BroadcastChannel || !crypto.randomUUID) return null;
    const width = 500;
    const height = Math.min(700, screen.availHeight);
    const left = Math.round(window.screenX + (window.outerWidth - width) / 2);
    const top = Math.max(0, Math.round(window.screenY + (window.outerHeight - height) / 2));
    child = window.open(
      "",
      "_blank",
      `popup,width=${width},height=${height},left=${left},top=${top}`,
    );
    if (!child) return null;
    child.opener = null;
    channel = new BroadcastChannel(POPUP_KEY + crypto.randomUUID());
    child.sessionStorage.setItem(POPUP_KEY, channel.name);

    // 请求授权地址期间，小窗使用与主页面相同的主题和入场样式。
    const doc = child.document;
    doc.title = title;
    doc.documentElement.lang = document.documentElement.lang;
    doc.documentElement.className = document.documentElement.className;
    doc.documentElement.dataset.theme = document.documentElement.dataset.theme;
    doc.documentElement.dataset.motionTier = document.documentElement.dataset.motionTier;
    document
      .querySelectorAll('link[rel="stylesheet"]')
      .forEach((s) => doc.head.append(s.cloneNode()));
    doc.body.className = "grid min-h-dvh place-items-center";

    const popup = child;
    const timer = window.setInterval(() => {
      // 跨站隔离也会让 WindowProxy 报告 closed，等焦点回到本站再处理。
      if (popup.closed && document.hasFocus()) {
        window.clearInterval(timer);
        onReturn(null);
      }
    }, 350);
    return {
      get body() {
        return popup.document.body;
      },
      navigate(target: URL) {
        if (popup.closed) return onReturn(null);
        const state = target.searchParams.get("state");
        if (!state || !channel) return onReturn({ kind: "invalid" });
        channel.onmessage = ({ data }) => {
          if (typeof data !== "string") return;
          const callback = readOAuthCallback(data);
          if (callback.kind === "exchange" && callback.body.state !== state)
            return onReturn({ kind: "invalid" });
          onReturn(callback);
        };
        popup.location.replace(target.href);
      },
      close() {
        window.clearInterval(timer);
        channel?.close();
        popup.close();
      },
    };
  } catch {
    channel?.close();
    child?.close();
    return null;
  }
}

// 仅子窗口保留随机通道名。两个回调入口都先交回一次性参数，令牌只在原页面兑换。
export function returnToLoginPage() {
  try {
    const name = sessionStorage.getItem(POPUP_KEY);
    if (!name) return false;
    sessionStorage.removeItem(POPUP_KEY);
    const channel = new BroadcastChannel(name);
    channel.postMessage(location.search);
    channel.close();
    window.close();
    return true;
  } catch {
    return false;
  }
}
