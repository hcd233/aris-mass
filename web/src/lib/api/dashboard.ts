import type {
  DashboardDimension,
  DashboardEndpointListRsp,
  DashboardErrorListRsp,
  DashboardHeatmapRsp,
  DashboardModelSeriesRsp,
  DashboardOverviewRsp,
  DashboardTopListRsp,
  DashboardTopSort,
  Granularity,
} from "../types";
import { API_PREFIX, request } from "./core";

export const dashboardApi = {
  async fetchDashboardOverview(params: {
    startTime: string;
    endTime: string;
    granularity: Granularity;
    uptimeBuckets: number;
  }): Promise<DashboardOverviewRsp> {
    const sp = new URLSearchParams({ ...params, uptimeBuckets: String(params.uptimeBuckets) });
    return request<DashboardOverviewRsp>(`${API_PREFIX}/audit/stats/dashboard/overview?${sp}`);
  },

  async fetchDashboardModelSeries(params: {
    startTime: string;
    endTime: string;
    granularity: Granularity;
  }): Promise<DashboardModelSeriesRsp> {
    const sp = new URLSearchParams(params);
    return request<DashboardModelSeriesRsp>(
      `${API_PREFIX}/audit/stats/dashboard/model/series?${sp}`,
    );
  },

  async fetchDashboardErrors(params: {
    startTime: string;
    endTime: string;
    limit: number;
  }): Promise<DashboardErrorListRsp> {
    const sp = new URLSearchParams({ ...params, limit: String(params.limit) });
    return request<DashboardErrorListRsp>(`${API_PREFIX}/audit/stats/dashboard/error/list?${sp}`);
  },

  async fetchDashboardEndpoints(params: {
    startTime: string;
    endTime: string;
    limit: number;
  }): Promise<DashboardEndpointListRsp> {
    const sp = new URLSearchParams({ ...params, limit: String(params.limit) });
    return request<DashboardEndpointListRsp>(
      `${API_PREFIX}/audit/stats/dashboard/endpoint/list?${sp}`,
    );
  },

  async fetchDashboardTop(params: {
    startTime: string;
    endTime: string;
    dimension: DashboardDimension;
    limit: number;
    /** 排序指标，缺省时后端按费用 */
    sortBy?: DashboardTopSort;
  }): Promise<DashboardTopListRsp> {
    const { startTime, endTime, dimension, limit, sortBy } = params;
    const sp = new URLSearchParams({ startTime, endTime, dimension, limit: String(limit) });
    if (sortBy) sp.set("sortBy", sortBy);
    return request<DashboardTopListRsp>(`${API_PREFIX}/audit/stats/dashboard/top/list?${sp}`);
  },

  async fetchDashboardHeatmap(params: {
    startTime: string;
    endTime: string;
    tz: string;
  }): Promise<DashboardHeatmapRsp> {
    const sp = new URLSearchParams(params);
    return request<DashboardHeatmapRsp>(`${API_PREFIX}/audit/stats/dashboard/heatmap?${sp}`);
  },
};
