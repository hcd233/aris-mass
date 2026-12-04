import type {
  AuditOptionListReq,
  AuditOptionListRsp,
  CronCallAuditOptionListReq,
  CronCallAuditOptionListRsp,
  DemoAccessAuditOptionListReq,
  DemoAccessAuditOptionListRsp,
  ListAuditLogsRsp,
  ListDemoAccessAuditsRsp,
} from "../types";
import { API_PREFIX, request } from "./core";

export const auditApi = {
  async listAuditLogs(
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
  ): Promise<ListAuditLogsRsp> {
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
    return request<ListAuditLogsRsp>(`${API_PREFIX}/audit/model/log/list?${sp}`, { signal });
  },

  async listAuditOptions(
    params: AuditOptionListReq,
    signal?: AbortSignal,
  ): Promise<AuditOptionListRsp> {
    const sp = new URLSearchParams();
    sp.set("field", params.field);
    if (params.keyword) sp.set("keyword", params.keyword);
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    return request<AuditOptionListRsp>(`${API_PREFIX}/audit/model/option/list?${sp}`, { signal });
  },

  async listCronCallAuditOptions(
    params: CronCallAuditOptionListReq,
    signal?: AbortSignal,
  ): Promise<CronCallAuditOptionListRsp> {
    const sp = new URLSearchParams();
    sp.set("field", params.field);
    if (params.keyword) sp.set("keyword", params.keyword);
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    return request<CronCallAuditOptionListRsp>(`${API_PREFIX}/audit/cron/option/list?${sp}`, {
      signal,
    });
  },

  async listDemoAccessAudits(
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
  ): Promise<ListDemoAccessAuditsRsp> {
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
    return request<ListDemoAccessAuditsRsp>(`${API_PREFIX}/audit/demo/log/list?${sp}`, { signal });
  },

  async listDemoAccessAuditOptions(
    params: DemoAccessAuditOptionListReq,
    signal?: AbortSignal,
  ): Promise<DemoAccessAuditOptionListRsp> {
    const sp = new URLSearchParams();
    sp.set("field", params.field);
    if (params.keyword) sp.set("keyword", params.keyword);
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    return request<DemoAccessAuditOptionListRsp>(`${API_PREFIX}/audit/demo/option/list?${sp}`, {
      signal,
    });
  },
};
