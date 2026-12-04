import type {
  AuthorizeOAuthReqBody,
  AuthorizeOAuthRspBody,
  CreateEndpointReqBody,
  CreateModelReqBody,
  ExchangeOAuthReqBody,
  ExchangeOAuthRspBody,
  ListModelsPageRsp,
  ListUpstreamRsp,
  PageInfo,
  ModelCapability,
  ModelListSortField,
  ModelSpecPrefillRsp,
  ModelUpdateRsp,
  OAuthProviderChoice,
  OAuthQuotaRspBody,
  ReauthOAuthReqBody,
  UpdateEndpointReqBody,
  UpdateModelReqBody,
} from "../types";
import { API_PREFIX, request } from "./core";

export const upstreamApi = {
  async listUpstream(
    page: number = 1,
    pageSize: number = 10,
    query?: string,
    username?: string,
    ownerUserID?: number,
    signal?: AbortSignal,
  ): Promise<ListUpstreamRsp> {
    const params = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
    if (query) params.set("query", query);
    if (username) params.set("username", username);
    if (ownerUserID) params.set("ownerUserID", String(ownerUserID));
    return request<ListUpstreamRsp>(`${API_PREFIX}/upstream/list?${params}`, { signal });
  },

  async listEndpointOptions(query: string, page: number, pageSize: number) {
    const params = new URLSearchParams({ page: String(page), pageSize: String(pageSize) });
    if (query) params.set("query", query);
    return request<{ items: { id: number; name: string }[]; pageInfo: PageInfo }>(
      `${API_PREFIX}/upstream/endpoint-options?${params}`,
    );
  },

  /**
   * 平铺模型列表（独立于分组视图的真分页）。
   * sortField 必须在 ModelListSortField 白名单内；后端对非法值静默回退默认列。
   */
  async listModelsPage(
    params: {
      page: number;
      pageSize: number;
      query?: string;
      sortField?: ModelListSortField;
      sort?: "asc" | "desc";
      status?: "enabled" | "disabled";
      endpointID?: number;
      capability?: ModelCapability;
      username?: string;
      ownerUserID?: number;
      missingOnly?: boolean;
    },
    signal?: AbortSignal,
  ): Promise<ListModelsPageRsp> {
    const sp = new URLSearchParams({
      page: String(params.page),
      pageSize: String(params.pageSize),
    });
    if (params.query) sp.set("query", params.query);
    if (params.sortField) sp.set("sortField", params.sortField);
    if (params.sort) sp.set("sort", params.sort);
    if (params.status) sp.set("status", params.status);
    if (params.endpointID) sp.set("endpointID", String(params.endpointID));
    if (params.capability) sp.set("capability", params.capability);
    if (params.ownerUserID) sp.set("ownerUserID", String(params.ownerUserID));
    if (params.missingOnly) sp.set("missingOnly", "true");
    if (params.username) sp.set("username", params.username);
    return request<ListModelsPageRsp>(`${API_PREFIX}/model/list?${sp}`, { signal });
  },

  async createEndpoint(body: CreateEndpointReqBody): Promise<void> {
    await request(`${API_PREFIX}/endpoint`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async updateEndpoint(id: number, body: UpdateEndpointReqBody): Promise<void> {
    await request(`${API_PREFIX}/endpoint?id=${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    });
  },

  async deleteEndpoint(id: number): Promise<void> {
    await request(`${API_PREFIX}/endpoint?id=${id}`, {
      method: "DELETE",
    });
  },

  /** 发起订阅账号授权，返回授权链接与一次性 state */
  async authorizeOAuthEndpoint(provider: OAuthProviderChoice): Promise<AuthorizeOAuthRspBody> {
    return request<AuthorizeOAuthRspBody>(`${API_PREFIX}/endpoint/oauth/authorize`, {
      method: "POST",
      body: JSON.stringify({ provider } satisfies AuthorizeOAuthReqBody),
    });
  },

  /** 用授权码完成订阅账号绑定（创建 OAuth 端点） */
  async exchangeOAuthEndpoint(body: ExchangeOAuthReqBody): Promise<ExchangeOAuthRspBody> {
    return request<ExchangeOAuthRspBody>(`${API_PREFIX}/endpoint/oauth/exchange`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  /** 重新授权既有订阅端点（凭据失效恢复） */
  async reauthOAuthEndpoint(id: number, body: ReauthOAuthReqBody): Promise<void> {
    await request(`${API_PREFIX}/endpoint/oauth/reauth?id=${id}`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  /** 手动触发一次额度探测（同步返回最新快照） */
  async probeOAuthQuota(id: number): Promise<OAuthQuotaRspBody> {
    return request<OAuthQuotaRspBody>(`${API_PREFIX}/endpoint/oauth/probe?id=${id}`, {
      method: "POST",
    });
  },

  async createModel(body: CreateModelReqBody): Promise<void> {
    await request(`${API_PREFIX}/model`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async updateModel(id: number, body: UpdateModelReqBody): Promise<ModelUpdateRsp> {
    return request<ModelUpdateRsp>(`${API_PREFIX}/model?id=${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    });
  },

  async deleteModel(id: number): Promise<void> {
    await request(`${API_PREFIX}/model?id=${id}`, {
      method: "DELETE",
    });
  },

  /** 模型规格导入：按上游模型名查 models.dev（自动填充用，未命中 found=false） */
  async prefillModelSpec(upstreamModel: string): Promise<ModelSpecPrefillRsp> {
    return request<ModelSpecPrefillRsp>(
      `${API_PREFIX}/model/spec/prefill?upstreamModel=${encodeURIComponent(upstreamModel)}`,
    );
  },
};
