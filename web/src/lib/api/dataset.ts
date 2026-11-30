import type {
  DatasetExportResult,
  DatasetFormatPreviewRsp,
  DatasetPreviewRsp,
  DatasetRecipe,
} from "../types";
import { API_BASE, API_PREFIX, ApiError, fetchWithAuth, request, resolveResponse } from "./core";

export const datasetApi = {
  async previewDataset(params: DatasetRecipe): Promise<DatasetPreviewRsp> {
    const sp = new URLSearchParams();
    if (params.minScore) sp.set("minScore", String(params.minScore));
    if (params.modelIds && params.modelIds.length > 0)
      sp.set("modelIds", params.modelIds.join(","));
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    return request<DatasetPreviewRsp>(`${API_PREFIX}/dataset/preview?${sp}`);
  },

  async previewDatasetFormat(
    params: DatasetRecipe & { offset?: number },
  ): Promise<DatasetFormatPreviewRsp> {
    const sp = new URLSearchParams();
    if (params.minScore) sp.set("minScore", String(params.minScore));
    if (params.modelIds && params.modelIds.length > 0)
      sp.set("modelIds", params.modelIds.join(","));
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);
    if (params.offset !== undefined) sp.set("offset", String(params.offset));
    return request<DatasetFormatPreviewRsp>(`${API_PREFIX}/dataset/sample?${sp}`);
  },

  /** 发起带 JWT 的 ShareGPT NDJSON 导出，交由下载端消费响应流。 */
  async exportDatasetStream(
    params: DatasetRecipe,
    signal?: AbortSignal,
  ): Promise<DatasetExportResult> {
    const sp = new URLSearchParams();
    if (params.minScore) sp.set("minScore", String(params.minScore));
    if (params.modelIds && params.modelIds.length > 0)
      sp.set("modelIds", params.modelIds.join(","));
    if (params.startTime) sp.set("startTime", params.startTime);
    if (params.endTime) sp.set("endTime", params.endTime);

    const res = await fetchWithAuth((headers) =>
      fetch(`${API_BASE}${API_PREFIX}/dataset/export?${sp}`, { headers, signal }),
    );

    // 统一错误契约：筛选无结果、权限不足等在开始流式输出前以 200 + {error} JSON 返回。
    const contentType = res.headers.get("content-type") ?? "";
    if (!contentType.includes("application/x-ndjson")) {
      await resolveResponse(res);
      throw new ApiError(res.status, "Unexpected export response");
    }
    if (!res.body) throw new ApiError(500, "No response body");

    return { body: res.body, total: Number(res.headers.get("X-Total-Sessions") ?? 0) };
  },
};
