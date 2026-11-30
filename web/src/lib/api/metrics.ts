import type { RuntimeMetricsRsp } from "../types";
import { API_PREFIX, request } from "./core";

export const metricsApi = {
  async getRuntimeMetrics(params: { range: string; since?: number }): Promise<RuntimeMetricsRsp> {
    const sp = new URLSearchParams({ range: params.range });
    if (params.since && params.since > 0) sp.set("since", String(params.since));
    return request<RuntimeMetricsRsp>(`${API_PREFIX}/metrics/runtime?${sp}`);
  },
};
