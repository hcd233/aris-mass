import type { CreateAPIKeyReqBody, CreateAPIKeyRsp, ListAPIKeysRsp } from "../types";
import { API_PREFIX, request } from "./core";

export const apiKeyApi = {
  async listAPIKeys(
    page: number = 1,
    pageSize: number = 20,
    query?: string,
    scope?: "mine",
    signal?: AbortSignal,
  ): Promise<ListAPIKeysRsp> {
    const params = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
    if (query) params.set("query", query);
    if (scope) params.set("scope", scope);
    return request<ListAPIKeysRsp>(`${API_PREFIX}/apikey/list?${params}`, { signal });
  },

  async createAPIKey(body: CreateAPIKeyReqBody): Promise<CreateAPIKeyRsp> {
    return request<CreateAPIKeyRsp>(`${API_PREFIX}/apikey`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async deleteAPIKey(id: number): Promise<void> {
    await request(`${API_PREFIX}/apikey?id=${id}`, {
      method: "DELETE",
    });
  },
};
