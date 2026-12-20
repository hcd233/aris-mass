import type { ModelCapability, ReasoningEffort, UpstreamModelItem } from "@/lib/types";
import { reasoningEffortsPatch } from "./model-efforts";
import { MODEL_CAPABILITIES } from "./model-list-params";

// 新建、编辑缺省规格和输入框占位共用默认值。
export const DEFAULT_CONTEXT_LENGTH = 256000;
export const DEFAULT_MAX_OUTPUT = 65536;

export interface ModelForm {
  original?: Pick<UpstreamModelItem, "id" | "modelId">;
  alias: string;
  modelId: string;
  modelIdTouched: boolean;
  syncHistory: boolean;
  upstreamModel: string;
  contextLength: number;
  maxOutputTokens: number;
  capabilities: ModelCapability[];
  reasoningEfforts: ReasoningEffort[];
  reasoningEffortsDirty: boolean;
  priority: number;
  weight: number;
}

export function initialModelForm(model?: UpstreamModelItem): ModelForm {
  const modelId = model?.modelId ?? "";
  return {
    original: model && { id: model.id, modelId },
    alias: model?.alias ?? "",
    modelId,
    modelIdTouched: !!model,
    syncHistory: false,
    upstreamModel: model?.upstreamModel ?? "",
    contextLength: model?.contextLength || DEFAULT_CONTEXT_LENGTH,
    maxOutputTokens: model?.maxOutputTokens || DEFAULT_MAX_OUTPUT,
    capabilities: model?.capabilities?.length ? [...model.capabilities] : ["text"],
    reasoningEfforts: [...(model?.reasoningEfforts ?? [])],
    reasoningEffortsDirty: false,
    priority: model?.priority ?? 0,
    weight: model?.weight ?? 1,
  };
}

// 开关和请求按同一个去空白后的 ID 判断，避免展示同步却没有提交新 ID。
export function canSyncHistory(form: ModelForm) {
  const id = form.modelId.trim();
  return !!form.original && !!id && id !== form.original.modelId.trim();
}

export function modelPayload(form: ModelForm) {
  const modelId = form.modelId.trim();
  return {
    alias: form.alias,
    ...(modelId ? { modelId } : {}),
    ...(form.syncHistory && canSyncHistory(form) ? { syncHistory: true } : {}),
    upstreamModel: form.upstreamModel,
    contextLength: form.contextLength,
    maxOutputTokens: form.maxOutputTokens,
    capabilities: MODEL_CAPABILITIES.filter((c) => form.capabilities.includes(c)),
    ...reasoningEffortsPatch(!form.original || form.reasoningEffortsDirty, form.reasoningEfforts),
    priority: form.priority,
    weight: form.weight,
  };
}
