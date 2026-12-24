import type {
  CallbackReqBody,
  CallbackRsp,
  LoginRsp,
  OAuth2Provider,
  RefreshTokenReqBody,
  RefreshTokenRsp,
} from "../types";
import { API_PREFIX, request } from "./core";

// 取消弹窗不会阻止浏览器处理迟到的 Set-Cookie；下一轮必须等前一轮响应结束。
let loginSettled = Promise.resolve();

export const authApi = {
  async oauth2Login(platform: OAuth2Provider): Promise<LoginRsp> {
    const start = () =>
      request<LoginRsp>(`${API_PREFIX}/oauth2/login?platform=${platform}`, {
        credentials: "include",
      });
    // state Cookie 在同源标签间共享；只锁发起请求，不等待第三方授权或回调。
    if (typeof globalThis.navigator?.locks?.request === "function")
      return navigator.locks.request("aris:oauth2-login", start);
    const login = loginSettled.then(start);
    loginSettled = login.then(
      () => undefined,
      () => undefined,
    );
    return login;
  },

  async oauth2Callback(body: CallbackReqBody): Promise<CallbackRsp> {
    return request<CallbackRsp>(`${API_PREFIX}/oauth2/callback`, {
      method: "POST",
      credentials: "include",
      body: JSON.stringify(body),
    });
  },

  async refreshToken(body: RefreshTokenReqBody): Promise<RefreshTokenRsp> {
    return request<RefreshTokenRsp>(`${API_PREFIX}/token/refresh`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },
};
