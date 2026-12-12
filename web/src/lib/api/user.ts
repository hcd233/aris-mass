import type {
  CommonRsp,
  DetailedUser,
  GetCurUserRsp,
  ListUsersRsp,
  UpdateUserReqBody,
} from "../types";
import { API_PREFIX, request } from "./core";

export const userApi = {
  async getCurrentUser(): Promise<GetCurUserRsp> {
    return request<GetCurUserRsp>(`${API_PREFIX}/user/current`);
  },

  async updateProfileName(current: DetailedUser, name: string): Promise<DetailedUser> {
    // PATCH 同时写入这三个字段，成功时只返回 EmptyRsp。
    const body: UpdateUserReqBody = {
      user: { name, email: current.email, avatar: current.avatar },
    };
    await request<CommonRsp>(`${API_PREFIX}/user`, {
      method: "PATCH",
      body: JSON.stringify(body),
    });
    return { ...current, name };
  },

  async listUsers(
    page: number,
    pageSize: number,
    opts?: { query?: string; permission?: string },
    signal?: AbortSignal,
  ): Promise<ListUsersRsp> {
    const params = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
    if (opts?.query) params.set("query", opts.query);
    if (opts?.permission) params.set("permission", opts.permission);
    return request<ListUsersRsp>(`${API_PREFIX}/user/list?${params}`, { signal });
  },

  async approveUser(id: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/user/approve?id=${id}`, { method: "POST" });
  },

  async demoteUser(id: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/user/demote?id=${id}`, { method: "POST" });
  },

  async deleteUser(id: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/user/delete?id=${id}`, { method: "DELETE" });
  },

  async setDemoUser(id: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/user/demo?id=${id}`, { method: "POST" });
  },

  async restoreDemoUser(id: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/user/demo/restore?id=${id}`, { method: "POST" });
  },
};
