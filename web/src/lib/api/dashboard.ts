import type {
  DashboardCacheSavingsRsp,
  DashboardDimension,
  DashboardEndpointListRsp,
  DashboardErrorListRsp,
  DashboardHarnessRsp,
  DashboardHeatmapRsp,
  DashboardModelSeriesRsp,
  DashboardOverviewRsp,
  DashboardTopListRsp,
  DashboardTopSort,
  Granularity,
} from "../types";
import { API_PREFIX, request } from "./core";

export const dashboardApi = {
  async fetchDashboardHarness(
    params: { startTime: string; endTime: string },
    signal?: AbortSignal,
  ): Promise<DashboardHarnessRsp> {
    const sp = new URLSearchParams(params);
    return request<DashboardHarnessRsp>(`${API_PREFIX}/audit/stats/dashboard/harness/list?${sp}`, {
      signal,
    });
  },

  async fetchDashboardCacheSavings(
    params: {
      startTime: string;
      endTime: string;
      groupBy: "model" | "endpoint";
    },
    signal?: AbortSignal,
  ): Promise<DashboardCacheSavingsRsp> {
    const sp = new URLSearchParams(params);
    return request<DashboardCacheSavingsRsp>(
      `${API_PREFIX}/audit/stats/dashboard/cache/list?${sp}`,
      { signal },
    );
  },

  async fetchDashboardOverview(
    params: {
      startTime: string;
      endTime: string;
      granularity: Granularity;
      uptimeBuckets: number;
    },
    signal?: AbortSignal,
  ): Promise<DashboardOverviewRsp> {
    const sp = new URLSearchParams({ ...params, uptimeBuckets: String(params.uptimeBuckets) });
    return request<DashboardOverviewRsp>(`${API_PREFIX}/audit/stats/dashboard/overview?${sp}`, {
      signal,
    });
  },

  async fetchDashboardModelSeries(
    params: {
      startTime: string;
      endTime: string;
      granularity: Granularity;
    },
    signal?: AbortSignal,
  ): Promise<DashboardModelSeriesRsp> {
    const sp = new URLSearchParams(params);
    return request<DashboardModelSeriesRsp>(
      `${API_PREFIX}/audit/stats/dashboard/model/series?${sp}`,
      { signal },
    );
  },

  async fetchDashboardErrors(
    params: {
      startTime: string;
      endTime: string;
      limit: number;
    },
    signal?: AbortSignal,
  ): Promise<DashboardErrorListRsp> {
    const sp = new URLSearchParams({ ...params, limit: String(params.limit) });
    return request<DashboardErrorListRsp>(`${API_PREFIX}/audit/stats/dashboard/error/list?${sp}`, {
      signal,
    });
  },

  async fetchDashboardEndpoints(
    params: {
      startTime: string;
      endTime: string;
      limit: number;
    },
    signal?: AbortSignal,
  ): Promise<DashboardEndpointListRsp> {
    const sp = new URLSearchParams({ ...params, limit: String(params.limit) });
    return request<DashboardEndpointListRsp>(
      `${API_PREFIX}/audit/stats/dashboard/endpoint/list?${sp}`,
      { signal },
    );
  },

  async fetchDashboardTop(
    params: {
      startTime: string;
      endTime: string;
      dimension: DashboardDimension;
      limit: number;
      /** 排序指标，缺省时后端按费用 */
      sortBy?: DashboardTopSort;
    },
    signal?: AbortSignal,
  ): Promise<DashboardTopListRsp> {
    const { startTime, endTime, dimension, limit, sortBy } = params;
    const sp = new URLSearchParams({ startTime, endTime, dimension, limit: String(limit) });
    if (sortBy) sp.set("sortBy", sortBy);
    return request<DashboardTopListRsp>(`${API_PREFIX}/audit/stats/dashboard/top/list?${sp}`, {
      signal,
    });
  },

  async fetchDashboardHeatmap(
    params: {
      startTime: string;
      endTime: string;
      tz: string;
    },
    signal?: AbortSignal,
  ): Promise<DashboardHeatmapRsp> {
    const sp = new URLSearchParams(params);
    return request<DashboardHeatmapRsp>(`${API_PREFIX}/audit/stats/dashboard/heatmap?${sp}`, {
      signal,
    });
  },
};
