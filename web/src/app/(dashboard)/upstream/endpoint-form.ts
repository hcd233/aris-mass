import type {
  CreateEndpointReqBody,
  EndpointAuthType,
  UpdateEndpointReqBody,
  UpstreamEndpointItem,
} from "@/lib/types";

export interface EndpointForm {
  name: string;
  /** 可见性；只有 admin 能选 public（普通用户表单恒为 private）。 */
  visibility: "private" | "public";
  openaiBaseURL: string;
  anthropicBaseURL: string;
  googleBaseURL: string;
  apiKey: string;
  supportOpenAIChatCompletion: boolean;
  supportOpenAIResponse: boolean;
  supportAnthropicMessage: boolean;
  supportGoogleInteraction: boolean;
  supportOpenAIDecision: boolean;
  ownerUserID?: number;
  ownerLabel?: string;
}

export const emptyEndpointForm: EndpointForm = {
  name: "",
  visibility: "private",
  openaiBaseURL: "",
  anthropicBaseURL: "",
  googleBaseURL: "",
  apiKey: "",
  supportOpenAIChatCompletion: true,
  supportOpenAIResponse: false,
  supportAnthropicMessage: false,
  supportOpenAIDecision: false,
  supportGoogleInteraction: false,
};

export function endpointEditForm(ep: UpstreamEndpointItem): EndpointForm {
  return {
    name: ep.name,
    visibility: ep.visibility,
    ownerUserID: ep.user?.id,
    openaiBaseURL: ep.openaiBaseURL,
    anthropicBaseURL: ep.anthropicBaseURL,
    googleBaseURL: ep.googleBaseURL ?? "",
    apiKey: "",
    supportOpenAIChatCompletion: ep.supportOpenAIChatCompletion,
    supportOpenAIResponse: ep.supportOpenAIResponse,
    supportAnthropicMessage: ep.supportAnthropicMessage,
    supportOpenAIDecision: ep.supportOpenAIDecision,
    supportGoogleInteraction: ep.supportGoogleInteraction ?? false,
  };
}

function protocolFields(form: EndpointForm) {
  return {
    openaiBaseURL: form.openaiBaseURL || undefined,
    anthropicBaseURL: form.anthropicBaseURL || undefined,
    supportOpenAIChatCompletion: form.supportOpenAIChatCompletion,
    supportOpenAIResponse: form.supportOpenAIResponse,
    supportAnthropicMessage: form.supportAnthropicMessage,
    supportOpenAIDecision: form.supportOpenAIDecision,
    supportGoogleInteraction: form.supportGoogleInteraction,
  };
}

export function createEndpointPayload(form: EndpointForm, isAdmin: boolean): CreateEndpointReqBody {
  return {
    ...protocolFields(form),
    name: form.name,
    visibility: isAdmin ? form.visibility : undefined,
    ownerUserID: isAdmin ? form.ownerUserID : undefined,
    googleBaseURL: form.googleBaseURL || undefined,
    apiKey: form.apiKey,
  };
}

export function updateEndpointPayload(
  form: EndpointForm,
  isAdmin: boolean,
  authType: EndpointAuthType | null,
): UpdateEndpointReqBody {
  const metadata = { name: form.name, visibility: isAdmin ? form.visibility : undefined };
  // 订阅端点由服务端固定连接和能力，更新时不得发送这些字段。
  if (authType !== null && authType !== "api_key") return metadata;
  return {
    ...metadata,
    ...protocolFields(form),
    googleBaseURL: form.googleBaseURL,
    apiKey: form.apiKey || undefined,
  };
}
