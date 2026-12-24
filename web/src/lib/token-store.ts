/**
 * 登录凭据（access / refresh token）的唯一读写入口，存于 localStorage。
 *
 * api-client（刷新与失效清理）和 AuthProvider（登录、登出、启动恢复）共用这一份，
 * 不再各自拼 key；SSR / 静态导出阶段没有 window，读取恒为 null、写入为空操作。
 */
const ACCESS_TOKEN_KEY = "access_token";
const REFRESH_TOKEN_KEY = "refresh_token";

function storage(): Storage | null {
  return typeof window === "undefined" ? null : localStorage;
}

export function getAccessToken(): string | null {
  return storage()?.getItem(ACCESS_TOKEN_KEY) ?? null;
}

export function getRefreshToken(): string | null {
  return storage()?.getItem(REFRESH_TOKEN_KEY) ?? null;
}

let credentials: { access: string | null; refresh: string | null; version: number } = {
  access: null,
  refresh: null,
  version: 0,
};

/** 本页成功续期沿用原身份。其他标签页的替换必须重新向服务端确认。 */
export function getSessionVersion() {
  const access = getAccessToken();
  const refresh = getRefreshToken();
  if (access !== credentials.access || refresh !== credentials.refresh) {
    credentials = { access, refresh, version: credentials.version + 1 };
  }
  return credentials.version;
}

export function isTokenChange(event: StorageEvent) {
  return event.key === null || event.key === ACCESS_TOKEN_KEY || event.key === REFRESH_TOKEN_KEY;
}

/** 写入凭据：只覆盖非空的字段（刷新接口不一定轮换 refresh token，空值保留旧凭据） */
export function saveTokens(
  tokens: { accessToken?: string | null; refreshToken?: string | null },
  renewal = false,
): void {
  const s = storage();
  if (!s) return;
  if (tokens.accessToken) s.setItem(ACCESS_TOKEN_KEY, tokens.accessToken);
  if (tokens.refreshToken) s.setItem(REFRESH_TOKEN_KEY, tokens.refreshToken);
  if (!renewal) credentials.version++;
  credentials.access = tokens.accessToken || credentials.access;
  credentials.refresh = tokens.refreshToken || credentials.refresh;
}

/** 清除全部凭据；返回清除前是否存有任一凭据（并发失效时据此只提示一次重新登录） */
export function clearTokens(): boolean {
  const s = storage();
  if (!s) return false;
  const hadTokens = s.getItem(ACCESS_TOKEN_KEY) !== null || s.getItem(REFRESH_TOKEN_KEY) !== null;
  s.removeItem(ACCESS_TOKEN_KEY);
  s.removeItem(REFRESH_TOKEN_KEY);
  credentials = { access: null, refresh: null, version: credentials.version + 1 };
  return hadTokens;
}
