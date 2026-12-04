import { api, ApiError } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import type { SessionMetadata } from "@/lib/types";

export type MetadataResult =
  | { status: "ready"; session: SessionMetadata }
  | { status: "not-found" | "unavailable" | "failed" };

export async function loadSessionMetadata(
  sessionId: number,
  isAdmin: boolean,
): Promise<MetadataResult> {
  try {
    const rsp = await api.getSessionMetadata(sessionId);
    return rsp?.session ? { status: "ready", session: rsp.session } : { status: "failed" };
  } catch (err) {
    if (err instanceof ApiError && err.status < 500) {
      const code = err.structured?.code;
      if (
        err.status === 401 ||
        err.status === 403 ||
        code === BusinessErrorCode.PermissionDenied ||
        code === BusinessErrorCode.Unauthorized
      ) {
        return { status: "unavailable" };
      }
      if (code === BusinessErrorCode.NotFound) {
        // 对普通用户和 Demo，10003 同时隐藏不在访问范围内的会话。
        return { status: isAdmin ? "not-found" : "unavailable" };
      }
    }
    return { status: "failed" };
  }
}
