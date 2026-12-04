import type {
  CommonRsp,
  ListCronCallAuditsRsp,
  ListCronJobsRsp,
  UpdateCronJobReqBody,
} from "../types";
import { API_PREFIX, request } from "./core";

export const cronApi = {
  async listCronJobs(
    params: {
      page: number;
      pageSize: number;
      query?: string;
      sort?: string;
      sortField?: string;
    },
    signal?: AbortSignal,
  ): Promise<ListCronJobsRsp> {
    const sp = new URLSearchParams({
      page: String(params.page),
      pageSize: String(params.pageSize),
    });
    if (params.query) sp.set("query", params.query);
    if (params.sort) sp.set("sort", params.sort);
    if (params.sortField) sp.set("sortField", params.sortField);
    return request<ListCronJobsRsp>(`${API_PREFIX}/cron/list?${sp}`, { signal });
  },

  async updateCronJob(body: UpdateCronJobReqBody): Promise<CommonRsp> {
    const payload: Record<string, unknown> = {};
    if (body.enabled !== undefined) payload.enabled = body.enabled;
    if (body.spec !== undefined) payload.spec = body.spec;
    return request<CommonRsp>(`${API_PREFIX}/cron?name=${encodeURIComponent(body.name)}`, {
      method: "PATCH",
      body: JSON.stringify(payload),
    });
  },

  async triggerCronJob(name: string): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/cron/trigger?name=${encodeURIComponent(name)}`, {
      method: "POST",
    });
  },

  async listCronCallAudits(
    params: {
      page: number;
      pageSize: number;
      query?: string;
      sort?: string;
      sortField?: string;
      startTime?: string;
      endTime?: string;
      filter?: string;
    },
    signal?: AbortSignal,
  ): Promise<ListCronCallAuditsRsp> {
    const sp = new URLSearchParams({
      page: String(params.page),
      pageSize: String(params.pageSize),
    });
    if (params.query) sp.set("query", params.query);
    if (params.sort) sp.set("sort", params.sort);
    if (params.sortField) sp.set("sortField", params.sortField);
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    if (params.filter) sp.set("filter", params.filter);
    return request<ListCronCallAuditsRsp>(`${API_PREFIX}/audit/cron/log/list?${sp}`, { signal });
  },
};
