import { toast } from "sonner";
import { detectBrowserLocale, translate } from "@/lib/i18n";
import { LOGIN_PATH, withBasePath } from "@/lib/routes";
import { clearTokens, getAccessToken, getRefreshToken, saveTokens } from "@/lib/token-store";
import { BusinessErrorCode, type StructuredError, parseError } from "../api-error-handler";

export const API_BASE = process.env.NEXT_PUBLIC_API_BASE_URL || "";

// Web 分区 API 前缀（与后端 constant.WebAPIPrefix 对应），全部接口路径由此派生，
// 禁止在各请求里重新硬编码（CR M2）。
export const API_PREFIX = "/api/web/v1";
const AUTH_TOAST_DURATION_MS = 10_000;

/**
 * 凭据已被清除的广播事件。
 *
 * api/core 是唯一持有刷新失败判定权的地方，但它不能直接改 AuthProvider 的 React state；
 * 由 AuthProvider 订阅该事件清空 user，避免出现「storage 已清、内存仍是已登录」的半登录态。
 */
export const AUTH_EXPIRED_EVENT = "aris:session-expired";

export class ApiError extends Error {
  status: number;
  body: string;
  /** 会话失效等错误可能已由请求层显示提示。 */
  notified = false;
  /** 解析得到的结构化错误（可能为空，如果 body 不是合法 JSON） */
  structured?: StructuredError;

  constructor(status: number, body: string) {
    super(`API error ${status}: ${body}`);
    this.name = "ApiError";
    this.status = status;
    this.body = body;

    // 自动尝试解析 body 中的结构化错误（兼容顶层 {code,message} 与统一 {error:{code,message}}）
    try {
      const parsed = JSON.parse(body);
      if (parsed && typeof parsed === "object") {
        const biz =
          parsed.code !== undefined
            ? (parsed as { code: number; message: string })
            : (parsed as { error?: { code?: number; message?: string } }).error;
        const message =
          biz?.message ?? (typeof biz?.code === "number" ? translate("error.unknown") : undefined);
        if (biz?.code !== undefined && message !== undefined) {
          this.structured = parseError({ code: biz.code, message });
          this.structured.httpStatus = status;
          this.structured.rawBody = body;
        }
      }
    } catch {
      // body 不是 JSON，不处理
    }
  }
}

/** 构造一个文案已本地化的 ApiError（用于本地判定出的失败，如刷新暂时不可用）。 */
function localizedError(status: number, code: number, messageKey: string): ApiError {
  const err = new ApiError(status, "");
  err.structured = {
    code,
    message: translate(messageKey),
    severity: "warning",
    messageKey,
    httpStatus: status,
  };
  return err;
}

/** 主动取消（AbortController）导致的失败不应弹错误提示。 */
export function isAbortError(err: unknown): boolean {
  return err instanceof Error && err.name === "AbortError";
}

// 该异常只代表管理端会话握手失败，不能用上游返回的裸状态码代替。
class SessionUnauthorized extends ApiError {
  constructor() {
    super(
      401,
      JSON.stringify({
        error: { code: BusinessErrorCode.Unauthorized, message: translate("error.unauthorized") },
      }),
    );
  }
}

let refreshing: Promise<void> | null = null;
let lastRefresh: { from: string | null; to: string } | null = null;

function getHeaders(): HeadersInit {
  const headers: HeadersInit = {
    "Content-Type": "application/json",
    "Accept-Language": detectBrowserLocale(),
  };
  const token = getAccessToken();
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  return headers;
}

/** 冷启和请求续期共用同一个刷新。只有明确未授权才清凭据；临时故障原样上抛。 */
export function refreshSession(): Promise<void> {
  if (refreshing) return refreshing;
  const refreshToken = getRefreshToken();
  const from = getAccessToken();
  refreshing = (async () => {
    if (!refreshToken) throw new SessionUnauthorized();
    const res = await fetch(`${API_BASE}${API_PREFIX}/token/refresh`, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept-Language": detectBrowserLocale() },
      body: JSON.stringify({ refreshToken }),
    });
    // 此端点的 10003 表示 refresh token 对应用户已被删除，不是网关的 HTTP 404。
    const body = (await resolveResponse(res, BusinessErrorCode.NotFound)) as {
      accessToken?: unknown;
      refreshToken?: unknown;
      error?: unknown;
    } | null;
    if (
      body?.error != null ||
      typeof body?.accessToken !== "string" ||
      !body.accessToken.trim() ||
      (body.refreshToken != null && typeof body.refreshToken !== "string")
    ) {
      throw new ApiError(res.status, translate("error.unknown"));
    }
    // 续期期间若用户已退出或重新登录，不用旧请求覆盖新会话。
    if (getRefreshToken() !== refreshToken || getAccessToken() !== from) {
      throw new SessionUnauthorized();
    }
    saveTokens({ accessToken: body.accessToken, refreshToken: body.refreshToken });
    lastRefresh = { from, to: body.accessToken };
  })()
    .catch((err: unknown) => {
      if (
        err instanceof SessionUnauthorized &&
        getRefreshToken() === refreshToken &&
        getAccessToken() === from
      ) {
        clearAuthAndPromptLogin(err);
      }
      throw err;
    })
    .finally(() => {
      refreshing = null;
    });
  return refreshing;
}

async function withSessionRetry<T>(send: () => Promise<T>, replay = true): Promise<T> {
  const sentToken = getAccessToken();
  try {
    return await send();
  } catch (err) {
    if (!(err instanceof SessionUnauthorized)) throw err;
    if (sentToken === getAccessToken()) {
      await refreshSession();
    } else if (
      !lastRefresh ||
      lastRefresh.from !== sentToken ||
      lastRefresh.to !== getAccessToken()
    ) {
      // 只允许在本次续期后的同一会话重发，不能拿新登录用户的凭据重放旧 POST。
      throw err;
    }
  }
  if (!replay)
    throw localizedError(401, BusinessErrorCode.Unauthorized, "error.retry_after_refresh");
  const retryToken = getAccessToken();
  try {
    return await send();
  } catch (err) {
    if (err instanceof SessionUnauthorized && getAccessToken() === retryToken) {
      clearAuthAndPromptLogin(err);
    }
    throw err;
  }
}

function clearAuthAndPromptLogin(err: SessionUnauthorized): void {
  const hadCredentials = clearTokens();
  window.dispatchEvent(new Event(AUTH_EXPIRED_EVENT));
  if (!hadCredentials) return;
  err.notified = true;
  toast.error(translate("auth.session_expired"), {
    description: translate("auth.please_login"),
    duration: AUTH_TOAST_DURATION_MS,
    action: {
      label: translate("auth.login"),
      onClick: () => {
        // 凭据失效需要整页重载清空内存态；replace 避免回退到已失效页面
        window.location.replace(withBasePath(LOGIN_PATH));
      },
    },
  });
}

export async function request<T>(path: string, options?: RequestInit): Promise<T> {
  return withSessionRetry(
    async () => {
      const res = await fetch(`${API_BASE}${path}`, {
        ...options,
        headers: { ...getHeaders(), ...options?.headers },
      });
      return (await resolveResponse(res)) as T;
    },
    ["GET", "HEAD", "OPTIONS"].includes((options?.method ?? "GET").toUpperCase()),
  );
}

/**
 * 公开只读接口（无需鉴权），仅携带 Accept-Language。
 * 同样遵循统一错误契约：body 携带 error 结构即抛错。
 */
export async function publicGet<T>(path: string, signal?: AbortSignal): Promise<T> {
  const headers: HeadersInit = {
    "Content-Type": "application/json",
    "Accept-Language": detectBrowserLocale(),
  };
  const res = await fetch(`${API_BASE}${path}`, { method: "GET", headers, signal });
  const body = await resolveResponse(res);
  return body as T;
}

/** 只检查握手：成功流直接交给调用方；其他响应在读取流之前解析一次。 */
export function fetchWithAuth(
  doFetch: (headers: HeadersInit) => Promise<Response>,
  streamType: "text/event-stream" | "application/x-ndjson",
): Promise<Response> {
  return withSessionRetry(async () => {
    const res = await doFetch(getHeaders());
    const mediaType = res.headers.get("content-type")?.split(";", 1)[0].trim().toLowerCase();
    if (mediaType === streamType) {
      if (!res.ok) throw new ApiError(res.status, translate("error.unknown"));
      return res;
    }
    // Playground 会透传上游 HTTP 401：只有明确的管理端错误码才续期；聊天 POST 不自动重发。
    const text = await res.text();
    const biz = extractBizError(parseBody(text));
    if (
      (res.status === 401 && streamType === "application/x-ndjson") ||
      ((res.status === 200 || res.status === 401) &&
        biz?.code === BusinessErrorCode.Unauthorized &&
        (streamType === "application/x-ndjson" || biz.message !== undefined))
    ) {
      throw new SessionUnauthorized();
    }
    throw new ApiError(res.status, text || translate("error.unknown"));
  }, streamType !== "text/event-stream");
}

/**
 * 从响应体中提取统一业务错误结构；body 无 error 或 error 为 null（成功）时返回 null。
 * 管理 API 统一错误契约：HTTP 200 + {error:{code,message}}，成功时 error 为 null 或缺失。
 */
function extractBizError(body: unknown): { code: number; message?: string } | null {
  if (!body || typeof body !== "object") return null;
  const err = (body as { error?: unknown }).error;
  if (!err || typeof err !== "object") return null;
  const biz = err as { code?: unknown; message?: unknown };
  if (
    typeof biz.code === "number" &&
    (typeof biz.message === "string" || biz.message === undefined)
  ) {
    return { code: biz.code, message: biz.message };
  }
  return null;
}

function parseBody(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

/** 管理 JSON 接口的两种未授权契约；其他 HTTP / 业务错误保留原貌。 */
export async function resolveResponse(res: Response, invalidCode?: number): Promise<unknown> {
  if (res.status === 401) throw new SessionUnauthorized();
  const text = await res.text();
  const body = parseBody(text);
  const biz = extractBizError(body);
  if (
    res.status === 200 &&
    biz &&
    (biz.code === BusinessErrorCode.Unauthorized || biz.code === invalidCode)
  ) {
    throw new SessionUnauthorized();
  }
  if (biz || !res.ok) throw new ApiError(res.status, text);
  return body;
}
