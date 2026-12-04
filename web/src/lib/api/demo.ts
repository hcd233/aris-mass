import type {
  AddDemoSessionsReqBody,
  CommonRsp,
  DemoLoginRsp,
  DemoStatusRsp,
  GetDemoConfigRsp,
  ListDemoSessionsRsp,
  UpdateDemoConfigReqBody,
} from "../types";
import { API_PREFIX, request } from "./core";

export const demoApi = {
  async getDemoStatus(): Promise<DemoStatusRsp> {
    return request<DemoStatusRsp>(`${API_PREFIX}/demo/status`);
  },

  async demoLogin(): Promise<DemoLoginRsp> {
    return request<DemoLoginRsp>(`${API_PREFIX}/demo/login`, { method: "POST" });
  },

  async getDemoConfig(): Promise<GetDemoConfigRsp> {
    return request<GetDemoConfigRsp>(`${API_PREFIX}/demo/config`);
  },

  async updateDemoConfig(body: UpdateDemoConfigReqBody): Promise<GetDemoConfigRsp> {
    return request<GetDemoConfigRsp>(`${API_PREFIX}/demo/config`, {
      method: "PATCH",
      body: JSON.stringify(body),
    });
  },

  async listDemoSessions(
    page = 1,
    pageSize = 100,
    signal?: AbortSignal,
  ): Promise<ListDemoSessionsRsp> {
    return request<ListDemoSessionsRsp>(
      `${API_PREFIX}/demo/sessions/list?page=${page}&pageSize=${pageSize}`,
      { signal },
    );
  },

  async addDemoSessions(body: AddDemoSessionsReqBody): Promise<ListDemoSessionsRsp> {
    return request<ListDemoSessionsRsp>(`${API_PREFIX}/demo/sessions`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async removeDemoSessions(ids: number[]): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/demo/sessions?ids=${ids.join(",")}`, {
      method: "DELETE",
    });
  },
};
