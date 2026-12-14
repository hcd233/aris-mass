import type {
  CallbackReqBody,
  CallbackRsp,
  LoginRsp,
  OAuth2Provider,
  RefreshTokenReqBody,
  RefreshTokenRsp,
} from "../types";
import { API_PREFIX, request } from "./core";

export const authApi = {
  async oauth2Login(platform: OAuth2Provider): Promise<LoginRsp> {
    return request<LoginRsp>(`${API_PREFIX}/oauth2/login?platform=${platform}`, {
      credentials: "include",
    });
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
