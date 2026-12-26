import { api, ApiError } from "@/lib/api-client";
import { BusinessErrorCode, parseError } from "@/lib/api-errors";
import type { SessionMetadata } from "@/lib/types";

export type MetadataResult =
  | { status: "ready"; session: SessionMetadata }
  | { status: "not-found" | "unavailable" | "failed"; messageKey?: string; traceId?: string };

export async function loadSessionMetadata(
  sessionId: number,
  isAdmin: boolean,
): Promise<MetadataResult> {
  try {
    const rsp = await api.getSessionMetadata(sessionId);
    return rsp?.session ? { status: "ready", session: rsp.session } : { status: "failed" };
  } catch (err) {
    return classifyMetadataFailure(err, isAdmin);
  }
}

export function classifyMetadataFailure(
  err: unknown,
  isAdmin: boolean,
): Exclude<MetadataResult, { status: "ready" }> {
  const parsed = (err instanceof ApiError && err.structured) || parseError(err);
  const { traceId } = parsed;
  const http = err instanceof ApiError ? err.status : parsed.httpStatus;
  if (!http || http < 500) {
    if (parsed.code === BusinessErrorCode.NotFound || (!parsed.code && http === 404)) {
      return { traceId, status: isAdmin ? "not-found" : "unavailable" };
    }
    if (
      parsed.code === BusinessErrorCode.PermissionDenied ||
      parsed.code === BusinessErrorCode.Unauthorized ||
      (!parsed.code && (http === 401 || http === 403))
    ) {
      return isAdmin && (parsed.code === BusinessErrorCode.PermissionDenied || http === 403)
        ? { traceId, status: "unavailable", messageKey: "error.no_permission" }
        : { traceId, status: "unavailable" };
    }
  }
  return { traceId, status: "failed", messageKey: parsed.messageKey };
}
