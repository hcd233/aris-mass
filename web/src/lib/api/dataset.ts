import type {
  DatasetExportResult,
  DatasetFormatPreviewRsp,
  DatasetPreviewRsp,
  DatasetRecipe,
} from "../types";
import { API_BASE, API_PREFIX, ApiError, fetchWithAuth, request, responseTraceId } from "./core";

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

    const res = await fetchWithAuth(
      (headers) => fetch(`${API_BASE}${API_PREFIX}/dataset/export?${sp}`, { headers, signal }),
      "application/x-ndjson",
    );
    const traceId = responseTraceId(res);
    if (!res.body) throw new ApiError(500, "", traceId);

    return { body: res.body, traceId, total: Number(res.headers.get("X-Total-Sessions") ?? 0) };
  },
};
