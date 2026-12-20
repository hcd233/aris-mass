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
import { auditListQuery, auditOptionQuery, type AuditListParams } from "./audit-query";
import { API_PREFIX, request } from "./core";

export const auditApi = {
  async listAuditLogs(params: AuditListParams, signal?: AbortSignal): Promise<ListAuditLogsRsp> {
    const sp = auditListQuery(params);
    return request<ListAuditLogsRsp>(`${API_PREFIX}/audit/model/log/list?${sp}`, { signal });
  },

  async listAuditOptions(
    params: AuditOptionListReq,
    signal?: AbortSignal,
  ): Promise<AuditOptionListRsp> {
    const sp = auditOptionQuery(params);
    return request<AuditOptionListRsp>(`${API_PREFIX}/audit/model/option/list?${sp}`, { signal });
  },

  async listCronCallAuditOptions(
    params: CronCallAuditOptionListReq,
    signal?: AbortSignal,
  ): Promise<CronCallAuditOptionListRsp> {
    const sp = auditOptionQuery(params);
    return request<CronCallAuditOptionListRsp>(`${API_PREFIX}/audit/cron/option/list?${sp}`, {
      signal,
    });
  },

  async listDemoAccessAudits(
    params: AuditListParams,
    signal?: AbortSignal,
  ): Promise<ListDemoAccessAuditsRsp> {
    const sp = auditListQuery(params);
    return request<ListDemoAccessAuditsRsp>(`${API_PREFIX}/audit/demo/log/list?${sp}`, { signal });
  },

  async listDemoAccessAuditOptions(
    params: DemoAccessAuditOptionListReq,
    signal?: AbortSignal,
  ): Promise<DemoAccessAuditOptionListRsp> {
    const sp = auditOptionQuery(params);
    return request<DemoAccessAuditOptionListRsp>(`${API_PREFIX}/audit/demo/option/list?${sp}`, {
      signal,
    });
  },
};
