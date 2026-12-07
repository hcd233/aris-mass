import type {
  CommonRsp,
  CreateShareReqBody,
  CreateShareRsp,
  DeleteSessionRsp,
  GetSessionImageRsp,
  GetSessionMetadataRsp,
  GetShareMetadataRsp,
  ListSessionMessagesRsp,
  ListSessionQuestionsRsp,
  ListSessionToolsRsp,
  ListSessionsRsp,
  ListShareMessagesRsp,
  ListShareToolsRsp,
  ListSharesRsp,
  ScoreSessionReqBody,
  ScoreSessionRsp,
  SessionOptionListReq,
  SessionOptionListRsp,
} from "../types";
import { API_PREFIX, publicGet, request } from "./core";

export const sessionApi = {
  async listSessions(
    params: {
      page: number;
      pageSize: number;
      sort?: string;
      sortField?: string;
      startTime?: string;
      endTime?: string;
      keyword?: string;
      filter?: string;
    },
    signal?: AbortSignal,
  ): Promise<ListSessionsRsp> {
    const sp = new URLSearchParams({
      page: String(params.page),
      pageSize: String(params.pageSize),
    });
    if (params.sort) sp.set("sort", params.sort);
    if (params.sortField) sp.set("sortField", params.sortField);
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    if (params.keyword) sp.set("keyword", params.keyword);
    if (params.filter) sp.set("filter", params.filter);
    return request<ListSessionsRsp>(`${API_PREFIX}/session/list?${sp}`, { signal });
  },

  async listSessionOptions(
    params: SessionOptionListReq,
    signal?: AbortSignal,
  ): Promise<SessionOptionListRsp> {
    const sp = new URLSearchParams();
    sp.set("field", params.field);
    if (params.keyword) sp.set("keyword", params.keyword);
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    return request<SessionOptionListRsp>(`${API_PREFIX}/session/option/list?${sp}`, { signal });
  },

  async getSessionMetadata(sessionId: number): Promise<GetSessionMetadataRsp> {
    return request<GetSessionMetadataRsp>(`${API_PREFIX}/session/metadata?id=${sessionId}`);
  },

  async listSessionMessages(
    sessionId: number,
    page: number = 1,
    pageSize: number = 50,
    signal?: AbortSignal,
  ): Promise<ListSessionMessagesRsp> {
    return request<ListSessionMessagesRsp>(
      `${API_PREFIX}/session/message/list?id=${sessionId}&page=${page}&pageSize=${pageSize}`,
      { signal },
    );
  },

  async listSessionQuestions(
    sessionId: number,
    signal?: AbortSignal,
  ): Promise<ListSessionQuestionsRsp> {
    return request<ListSessionQuestionsRsp>(`${API_PREFIX}/session/question/list?id=${sessionId}`, {
      signal,
    });
  },

  async getSessionImage(sessionId: number, sha256: string): Promise<GetSessionImageRsp> {
    return request<GetSessionImageRsp>(
      `${API_PREFIX}/session/image?id=${sessionId}&sha256=${encodeURIComponent(sha256)}`,
    );
  },

  async listSessionTools(
    sessionId: number,
    page: number = 1,
    pageSize: number = 20,
    query: string = "",
    signal?: AbortSignal,
  ): Promise<ListSessionToolsRsp> {
    const q = query ? `&query=${encodeURIComponent(query)}` : "";
    return request<ListSessionToolsRsp>(
      `${API_PREFIX}/session/tool/list?id=${sessionId}&page=${page}&pageSize=${pageSize}${q}`,
      { signal },
    );
  },

  async scoreSession(body: ScoreSessionReqBody): Promise<ScoreSessionRsp> {
    return request<ScoreSessionRsp>(`${API_PREFIX}/session/score`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async deleteScoreSession(sessionId: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/session/score?id=${sessionId}`, {
      method: "DELETE",
    });
  },

  async createShare(body: CreateShareReqBody): Promise<CreateShareRsp> {
    return request<CreateShareRsp>(`${API_PREFIX}/session/share`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async listShares(
    page: number = 1,
    pageSize: number = 20,
    signal?: AbortSignal,
  ): Promise<ListSharesRsp> {
    return request<ListSharesRsp>(
      `${API_PREFIX}/session/share/list?page=${page}&pageSize=${pageSize}`,
      { signal },
    );
  },

  async deleteShare(shareId: string): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/session/share?id=${encodeURIComponent(shareId)}`, {
      method: "DELETE",
    });
  },

  async deleteSession(sessionId: number): Promise<DeleteSessionRsp> {
    const rsp = await sessionApi.batchDeleteSessions([sessionId]);
    if (rsp.failures?.length || rsp.deletedCount !== 1) {
      throw new Error(rsp.failures?.[0]?.error || "Server did not confirm the session was deleted");
    }
    return rsp;
  },

  async batchDeleteSessions(ids: number[]): Promise<DeleteSessionRsp> {
    return request<DeleteSessionRsp>(`${API_PREFIX}/session?ids=${ids.join(",")}`, {
      method: "DELETE",
    });
  },

  /**
   * Get shared session metadata (public, no auth).
   */
  async getShareMetadata(shareId: string): Promise<GetShareMetadataRsp> {
    return publicGet<GetShareMetadataRsp>(
      `${API_PREFIX}/session/share/metadata?id=${encodeURIComponent(shareId)}`,
    );
  },

  /**
   * List shared session messages with pagination (public, no auth).
   */
  async listShareMessages(
    shareId: string,
    page: number = 1,
    pageSize: number = 50,
    signal?: AbortSignal,
  ): Promise<ListShareMessagesRsp> {
    return publicGet<ListShareMessagesRsp>(
      `${API_PREFIX}/session/share/message/list?id=${encodeURIComponent(shareId)}&page=${page}&pageSize=${pageSize}`,
      signal,
    );
  },

  /**
   * Get an image referenced by a shared session (public, no auth).
   */
  async getShareImage(shareId: string, sha256: string): Promise<GetSessionImageRsp> {
    return publicGet<GetSessionImageRsp>(
      `${API_PREFIX}/session/share/image?id=${encodeURIComponent(shareId)}&sha256=${encodeURIComponent(sha256)}`,
    );
  },

  /**
   * List shared session tools with pagination (public, no auth).
   */
  async listShareTools(
    shareId: string,
    page: number = 1,
    pageSize: number = 20,
    query: string = "",
    signal?: AbortSignal,
  ): Promise<ListShareToolsRsp> {
    const q = query ? `&query=${encodeURIComponent(query)}` : "";
    return publicGet<ListShareToolsRsp>(
      `${API_PREFIX}/session/share/tool/list?id=${encodeURIComponent(shareId)}&page=${page}&pageSize=${pageSize}${q}`,
      signal,
    );
  },
};
