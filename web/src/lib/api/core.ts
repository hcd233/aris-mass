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
  /** 解析得到的结构化错误（可能为空，如果 body 不是合法 JSON） */
  structured?: StructuredError;

  constructor(status: number, body: string) {
    super(`API error ${status}: ${body}`);
    this.name = "ApiError";
    this.status = status;
    this.body = body;

    // 自动尝试解析 body 中的结构化错误（兼容顶层 {code,message} 与统一 {error:{code,message}}）
    const parsed = safeParseJson(body);
    if (parsed && typeof parsed === "object") {
      const record = parsed as {
        code?: number;
        message?: string;
        error?: { code?: number; message?: string };
      };
      const biz = record.code !== undefined ? record : record.error;
      if (biz && biz.code !== undefined && biz.message !== undefined) {
        this.structured = parseError({ code: biz.code, message: biz.message });
        this.structured.httpStatus = status;
        this.structured.rawBody = body;
      }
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

function safeParseJson(text: string): unknown {
  try {
    return text ? JSON.parse(text) : null;
  } catch {
    return null;
  }
}

/**
 * 刷新结果三态：只有 `invalid` 才代表凭据确实失效、可以登出；
 * `transient`（限流 / 5xx / 网络故障）必须保留凭据，否则一次抖动就把用户踢下线。
 */
type RefreshOutcome = "refreshed" | "invalid" | "transient";

let refreshing: Promise<RefreshOutcome> | null = null;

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

async function tryRefreshToken(): Promise<RefreshOutcome> {
  if (refreshing) return refreshing;

  refreshing = (async () => {
    const refreshToken = getRefreshToken();
    if (!refreshToken) return "invalid";

    try {
      const res = await fetch(`${API_BASE}${API_PREFIX}/token/refresh`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ refreshToken }),
      });
      // 统一错误契约：刷新接口错误也以 200 + {error} 返回，成功与否只看 accessToken 字段。
      const data = safeParseJson(await res.text());
      const accessToken =
        data && typeof data === "object" ? (data as { accessToken?: unknown }).accessToken : null;
      if (typeof accessToken === "string" && accessToken) {
        const nextRefresh =
          data && typeof data === "object"
            ? (data as { refreshToken?: unknown }).refreshToken
            : null;
        saveTokens({
          accessToken,
          refreshToken: typeof nextRefresh === "string" ? nextRefresh : null,
        });
        return "refreshed";
      }
      if (!res.ok) return "transient";
      return extractBizError(data)?.code === BusinessErrorCode.Unauthorized
        ? "invalid"
        : "transient";
    } catch {
      return "transient";
    } finally {
      refreshing = null;
    }
  })();

  return refreshing;
}

const IDEMPOTENT_METHODS = new Set(["GET", "HEAD", "OPTIONS"]);

/** 自动重放只对幂等方法安全：非幂等请求重试会造成重复创建 / 删除 / 计费。 */
function isIdempotent(options?: RequestInit): boolean {
  return IDEMPOTENT_METHODS.has((options?.method ?? "GET").toUpperCase());
}

/**
 * 401/未授权处理：等待（或触发）一次 token 刷新后重试原请求。
 * tryRefreshToken 内部以 Promise 做并发去重，因此并发未授权会共享同一次刷新，
 * 不会出现"一个请求刷新成功、另一个请求误判已重试而强制登出"的竞态。
 * 刷新后仍未授权（refresh token 已失效）才清空凭据并提示重新登录。
 */
async function handleAuthFailure<T>(path: string, options?: RequestInit): Promise<T> {
  const outcome = await tryRefreshToken();
  if (outcome === "invalid") {
    clearAuthAndPromptLogin();
    throw new ApiError(401, "Authentication required");
  }
  if (outcome === "transient") {
    throw localizedError(503, 0, "error.http_503");
  }
  if (!isIdempotent(options)) {
    // 凭据已续期但请求不能重放：让用户显式重试，避免副作用被执行两次。
    throw localizedError(401, BusinessErrorCode.Unauthorized, "error.retry_after_refresh");
  }

  const retryRes = await fetch(`${API_BASE}${path}`, {
    ...options,
    headers: { ...getHeaders(), ...options?.headers },
  });

  if (retryRes.status === 401) {
    clearAuthAndPromptLogin();
    throw new ApiError(401, "Authentication required");
  }

  const retryBody = await resolveResponse(retryRes);
  // 统一契约下未授权以 200 + {error:{code:10001}} 返回，同样视为凭据失效
  if (extractBizError(retryBody)?.code === BusinessErrorCode.Unauthorized) {
    clearAuthAndPromptLogin();
    throw new ApiError(401, "Authentication required");
  }
  return retryBody as T;
}

function clearAuthAndPromptLogin(): void {
  const hadCredentials = clearTokens();
  window.dispatchEvent(new Event(AUTH_EXPIRED_EVENT));
  // 并发 401 会各自走到这里：凭据已经清理过就不再重复弹 toast
  if (!hadCredentials) return;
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
  const res = await fetch(`${API_BASE}${path}`, {
    ...options,
    headers: { ...getHeaders(), ...options?.headers },
  });

  if (res.status === 401) {
    return handleAuthFailure<T>(path, options);
  }

  // 统一错误契约：管理 API 除 proxy 外恒返回 HTTP 200，错误语义由 body.error 承载。
  // 只要有合法 error 结构即抛错（10001 未授权除外，走 token 刷新流程）。
  const body = await resolveResponse(res);
  if (extractBizError(body)?.code === BusinessErrorCode.Unauthorized) {
    return handleAuthFailure<T>(path, options);
  }

  return body as T;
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

/** 主动取消（AbortController）导致的失败不应弹错误提示。 */
export function isAbortError(err: unknown): boolean {
  return err instanceof Error && err.name === "AbortError";
}

type StreamAttempt =
  { kind: "stream"; res: Response } | { kind: "unauthorized" } | { kind: "error"; error: ApiError };

/**
 * 发起一次流式请求并判定握手结果。
 *
 * 统一错误契约下鉴权失败是 200 + {error:{code:10001}} 而非真 401，且响应体不是流；
 * 只有「响应体确实是期望的流类型」才算握手成功，其余情况读出错误体统一解析。
 */
async function streamAttempt(
  doFetch: (headers: HeadersInit) => Promise<Response>,
  expectStream: (contentType: string) => boolean,
): Promise<StreamAttempt> {
  const res = await doFetch(getHeaders());
  if (res.status === 401) return { kind: "unauthorized" };

  const contentType = res.headers.get("content-type") ?? "";
  if (expectStream(contentType)) return { kind: "stream", res };

  const text = await res.text();
  const biz = extractBizError(safeParseJson(text));
  if (biz?.code === BusinessErrorCode.Unauthorized) return { kind: "unauthorized" };
  if (biz || !res.ok) return { kind: "error", error: new ApiError(res.status, text) };
  return { kind: "error", error: new ApiError(res.status, "Unexpected non-stream response") };
}

/**
 * 流式接口的鉴权包装：握手阶段鉴权失败时刷新一次 token 再重发。
 *
 * 流式响应不能先整体解析，因此不走 request()；`expectStream` 由调用方按自身协议给出
 * （NDJSON / SSE），用于区分「流已开始」与「握手即失败」。
 * `retryable=false`（非幂等流，如会计费的 Playground 调用）只刷新凭据、不重发请求。
 */
export async function fetchStreamWithAuth(
  doFetch: (headers: HeadersInit) => Promise<Response>,
  expectStream: (contentType: string) => boolean,
  retryable = true,
): Promise<Response> {
  const first = await streamAttempt(doFetch, expectStream);
  if (first.kind === "stream") return first.res;
  if (first.kind === "error") throw first.error;

  const outcome = await tryRefreshToken();
  if (outcome === "invalid") {
    clearAuthAndPromptLogin();
    throw new ApiError(401, "Authentication required");
  }
  if (outcome === "transient") {
    throw localizedError(503, 0, "error.http_503");
  }
  if (!retryable) {
    throw localizedError(401, BusinessErrorCode.Unauthorized, "error.retry_after_refresh");
  }

  const second = await streamAttempt(doFetch, expectStream);
  if (second.kind === "stream") return second.res;
  if (second.kind === "unauthorized") {
    clearAuthAndPromptLogin();
    throw new ApiError(401, "Authentication required");
  }
  throw second.error;
}

/**
 * 从响应体中提取统一业务错误结构；body 无 error 或 error 为 null（成功）时返回 null。
 * 管理 API 统一错误契约：HTTP 200 + {error:{code,message}}，成功时 error 为 null 或缺失。
 */
function extractBizError(body: unknown): { code: number; message: string } | null {
  if (!body || typeof body !== "object") return null;
  const err = (body as { error?: unknown }).error;
  if (!err || typeof err !== "object") return null;
  const biz = err as { code?: unknown; message?: unknown };
  if (typeof biz.code === "number" && typeof biz.message === "string") {
    return { code: biz.code, message: biz.message };
  }
  return null;
}

/**
 * 读取响应并按统一错误契约解析：
 * - body 携带合法 error 结构 → 抛 ApiError（10001 未授权豁免，由调用方决定刷新/登出流程）
 * - 非 2xx 且无 error 结构（理论仅在异常路径出现）→ 抛 ApiError
 * - 其余情况返回解析后的 body（可能为 null，如空 body / 非 JSON）
 */
async function resolveResponse(res: Response): Promise<unknown> {
  const text = await res.text();
  const body = safeParseJson(text);
  const bizErr = extractBizError(body);
  if (bizErr && bizErr.code !== BusinessErrorCode.Unauthorized) {
    throw new ApiError(res.status, text);
  }
  if (!res.ok) {
    throw new ApiError(res.status, text);
  }
  return body;
}
