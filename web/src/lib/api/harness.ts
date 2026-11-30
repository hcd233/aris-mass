import type {
  CommonRsp,
  HarnessRuleReqBody,
  HarnessRuleRsp,
  ListHarnessRulesRsp,
  PreviewHarnessRsp,
} from "../types";
import { API_PREFIX, request } from "./core";

export const harnessApi = {
  async listHarnessRules(): Promise<ListHarnessRulesRsp> {
    return request<ListHarnessRulesRsp>(`${API_PREFIX}/harness/rule/list`);
  },

  async createHarnessRule(body: HarnessRuleReqBody): Promise<HarnessRuleRsp> {
    return request<HarnessRuleRsp>(`${API_PREFIX}/harness/rule`, {
      method: "POST",
      body: JSON.stringify(body),
    });
  },

  async updateHarnessRule(id: number, body: HarnessRuleReqBody): Promise<HarnessRuleRsp> {
    return request<HarnessRuleRsp>(`${API_PREFIX}/harness/rule?id=${id}`, {
      method: "PATCH",
      body: JSON.stringify(body),
    });
  },

  async deleteHarnessRule(id: number): Promise<CommonRsp> {
    return request<CommonRsp>(`${API_PREFIX}/harness/rule?id=${id}`, { method: "DELETE" });
  },

  async previewHarnessRule(ua: string): Promise<PreviewHarnessRsp> {
    return request<PreviewHarnessRsp>(`${API_PREFIX}/harness/rule/preview`, {
      method: "POST",
      body: JSON.stringify({ ua }),
    });
  },
};
