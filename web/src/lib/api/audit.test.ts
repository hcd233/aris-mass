import { describe, expect, it, vi } from "vitest";
import { auditApi } from "./audit";
import { request } from "./core";
import { cronApi } from "./cron";

vi.mock("./core", () => ({ API_PREFIX: "/api/web/v1", request: vi.fn() }));

const times = { startTime: "2026-12-01T01:02:03Z", endTime: "2026-12-02T01:02:03Z" };
const encodedTimes = "startTime=2026-12-01T01%3A02%3A03Z&endTime=2026-12-02T01%3A02%3A03Z";

describe("审计请求", () => {
  it.each([
    ["model", auditApi.listAuditLogs],
    ["cron", cronApi.listCronCallAudits],
    ["demo", auditApi.listDemoAccessAudits],
  ] as const)("%s 列表透传分页、排序、关键词、筛选与取消信号，省略空条件", async (kind, list) => {
    const signal = new AbortController().signal;
    const path = `/api/web/v1/audit/${kind}/log/list?page=2&pageSize=50`;
    await list(
      {
        page: 2,
        pageSize: 50,
        query: "a+b & 10%",
        filter: 'status:"bad job"',
        sort: "asc",
        sortField: "id",
        ...times,
      },
      signal,
    );
    expect(request).toHaveBeenLastCalledWith(
      `${path}&query=a%2Bb+%26+10%25&sort=asc&sortField=id&${encodedTimes}&filter=status%3A%22bad+job%22`,
      { signal },
    );
    await list({ page: 2, pageSize: 50, query: "", filter: "" });
    expect(request).toHaveBeenLastCalledWith(path, { signal: undefined });
  });

  it("各页的选项保留字段、可选关键词、时间和取消信号", async () => {
    const signal = new AbortController().signal;
    await auditApi.listAuditOptions({ field: "ua", keyword: "cli/1.0", ...times }, signal);
    await auditApi.listCronCallAuditOptions({ field: "type", ...times }, signal);
    await auditApi.listDemoAccessAuditOptions({ field: "module", keyword: "" }, signal);
    for (const path of [
      `model/option/list?field=ua&keyword=cli%2F1.0&${encodedTimes}`,
      `cron/option/list?field=type&${encodedTimes}`,
      "demo/option/list?field=module",
    ]) {
      expect(request).toHaveBeenCalledWith(`/api/web/v1/audit/${path}`, { signal });
    }
  });
});
