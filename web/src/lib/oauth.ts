import type { OAuth2Provider } from "./types";

export interface OAuthCallbackParams {
  code: string;
  state: string;
}

export type OAuthCallback =
  | { kind: "none" | "denied" | "incomplete" | "invalid" }
  | { kind: "exchange"; body: OAuthCallbackParams & { platform: OAuth2Provider } };

/** 仅真正没有回调信息的入口允许恢复已有会话。 */
export function readOAuthCallback(search: string): OAuthCallback {
  const query = new URLSearchParams(search);
  if (query.has("error") || query.has("error_description") || query.has("error_uri"))
    return { kind: "denied" };
  if (!query.has("code") && !query.has("state")) return { kind: "none" };
  const code = query.get("code");
  const state = query.get("state");
  if (!code || !state) return { kind: "incomplete" };
  const platform = resolveOAuthPlatform(state);
  if (!platform) return { kind: "invalid" };
  return { kind: "exchange", body: { code, state, platform } };
}

/**
 * 解析 state 中的 provider 前缀（如 `provider:github:<random>`）。
 * 格式不符返回 null —— 调用方应显式报错，禁止静默降级到默认平台。
 */
export function resolveOAuthPlatform(state: string): OAuth2Provider | null {
  const match = state.match(/^provider:(github|google):/);
  return match ? (match[1] as OAuth2Provider) : null;
}
