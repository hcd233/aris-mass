import type {
  CommonRsp,
  CreateTriggerReqBody,
  DeleteTriggerRsp,
  ListTriggerRsp,
  UpdateTriggerReqBody,
} from "../types";
import { API_PREFIX, request } from "./core";

export const triggerApi = {
  async createTrigger(body: CreateTriggerReqBody): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/trigger`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async listTrigger(
    page: number,
    pageSize: number,
    query?: string,
    signal?: AbortSignal,
  ): Promise<ListTriggerRsp> {
    const params = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
    if (query) params.set("query", query);
    return request<ListTriggerRsp>(`${API_PREFIX}/trigger/list?${params}`, { signal });
  },

  async deleteTrigger(id: number): Promise<DeleteTriggerRsp> {
    return request<DeleteTriggerRsp>(`${API_PREFIX}/trigger?ids=${id}`, { method: "DELETE" });
  },

  async batchDeleteTrigger(ids: number[]): Promise<DeleteTriggerRsp> {
    return request<DeleteTriggerRsp>(`${API_PREFIX}/trigger?ids=${ids.join(",")}`, {
      method: "DELETE",
    });
  },

  async updateTrigger(id: number, body: UpdateTriggerReqBody): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/trigger?id=${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    });
  },
};
