import type {
  AuditOptionListReq,
  CronCallAuditOptionListReq,
  DemoAccessAuditOptionListReq,
} from "../types";

export interface AuditListParams {
  page: number;
  pageSize: number;
  query?: string;
  sort?: string;
  sortField?: string;
  startTime?: string;
  endTime?: string;
  filter?: string;
}

export function auditListQuery(params: AuditListParams) {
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
  return sp;
}

export function auditOptionQuery(
  params: AuditOptionListReq | CronCallAuditOptionListReq | DemoAccessAuditOptionListReq,
) {
  const sp = new URLSearchParams({ field: params.field });
  if (params.keyword) sp.set("keyword", params.keyword);
  if (params.startTime) sp.set("startTime", params.startTime);
  if (params.endTime) sp.set("endTime", params.endTime);
  return sp;
}
