import { describe, expect, it } from "vitest";
import {
  createEndpointPayload,
  emptyEndpointForm,
  endpointEditForm,
  updateEndpointPayload,
} from "@/app/(dashboard)/upstream/endpoint-form";
import type { UpstreamEndpointItem } from "@/lib/types";

const googleBaseURL = "https://generativelanguage.googleapis.com/v1beta";
const googleOnly = {
  ...emptyEndpointForm,
  name: "Google",
  apiKey: "upstream-key",
  supportOpenAIChatCompletion: false,
  supportGoogleInteraction: true,
  googleBaseURL,
};

const endpoint: UpstreamEndpointItem = {
  id: 1,
  name: "Mixed",
  authType: "api_key",
  visibility: "private",
  maskedAPIKey: "••••••••",
  openaiBaseURL: "https://api.openai.com/v1",
  anthropicBaseURL: "https://api.anthropic.com/v1",
  googleBaseURL,
  supportOpenAIChatCompletion: true,
  supportOpenAIResponse: true,
  supportAnthropicMessage: true,
  supportOpenAIDecision: false,
  supportGoogleInteraction: true,
  createdAt: "",
  updatedAt: "",
};

describe("Google Interactions 上游表单", () => {
  it("保留已有创建默认值，不预填 Google 地址或启用能力", () => {
    expect(emptyEndpointForm).toMatchObject({
      googleBaseURL: "",
      supportGoogleInteraction: false,
      supportOpenAIChatCompletion: true,
    });
  });

  it("创建纯 Google 端点不要求 OpenAI 或 Anthropic 地址", () => {
    const body = JSON.parse(JSON.stringify(createEndpointPayload(googleOnly, false)));
    expect(body).toEqual({
      name: "Google",
      apiKey: "upstream-key",
      supportOpenAIChatCompletion: false,
      supportOpenAIResponse: false,
      supportAnthropicMessage: false,
      supportOpenAIDecision: false,
      supportGoogleInteraction: true,
      googleBaseURL,
    });
  });

  it("混合端点可复制配置创建，也可回填编辑，不把掩码当作新密钥", () => {
    const form = endpointEditForm(endpoint);
    expect(form.apiKey).toBe("");
    const protocols = {
      googleBaseURL,
      supportGoogleInteraction: true,
      openaiBaseURL: endpoint.openaiBaseURL,
      supportOpenAIChatCompletion: true,
      supportOpenAIResponse: true,
      anthropicBaseURL: endpoint.anthropicBaseURL,
      supportAnthropicMessage: true,
    };
    expect(form).toMatchObject(protocols);
    expect(createEndpointPayload({ ...form, apiKey: "new-key" }, true)).toMatchObject(protocols);
    const update = updateEndpointPayload(form, true, "api_key");
    expect(update).toMatchObject(protocols);
    expect(update.apiKey).toBeUndefined();
  });

  it("可在编辑中关闭 Google 并清空其地址，不改其它能力", () => {
    const form = {
      ...endpointEditForm(endpoint),
      googleBaseURL: "",
      supportGoogleInteraction: false,
    };
    expect(updateEndpointPayload(form, true, "api_key")).toMatchObject({
      googleBaseURL: "",
      supportGoogleInteraction: false,
      supportOpenAIResponse: true,
    });
  });

  it("编辑订阅端点不提交任何连接配置", () => {
    const form = endpointEditForm(endpoint);
    expect(updateEndpointPayload(form, true, "oauth_openai")).toEqual({
      name: "Mixed",
      visibility: "private",
    });
  });
});
