import type { ModelCapability, ModelSpecPrefillRsp, ReasoningEffort } from "@/lib/types";
import type { ModelForm } from "./model-form";

// 推理强度档位全集（由弱到强，与后端 enum.ReasoningEfforts 一致）
export const REASONING_EFFORTS: ReasoningEffort[] = [
  "none",
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
];

// text 为必选模态：models.dev 命中结果缺 text 时补上，避免把表单推进保存校验失败的态
function ensureText(caps: ModelCapability[]): ModelCapability[] {
  return caps.includes("text") ? caps : ["text", ...caps];
}

export function applyModelSpec(form: ModelForm, name: string, rsp: ModelSpecPrefillRsp): ModelForm {
  if (
    !rsp.found ||
    !rsp.sourceProvider?.trim() ||
    rsp.lookupIssue ||
    form.upstreamModel.trim() !== name
  )
    return form;
  const issues = rsp.specIssues ?? [];
  const keepEfforts = issues.includes("reasoningEfforts");
  return {
    ...form,
    contextLength: (!issues.includes("contextLength") && rsp.contextLength) || form.contextLength,
    maxOutputTokens:
      (!issues.includes("maxOutputTokens") && rsp.maxOutputTokens) || form.maxOutputTokens,
    capabilities:
      !issues.includes("capabilities") && rsp.capabilities?.length
        ? ensureText([...rsp.capabilities])
        : form.capabilities,
    reasoningEfforts: keepEfforts ? form.reasoningEfforts : [...(rsp.reasoningEfforts ?? [])],
    reasoningEffortsDirty: !keepEfforts || form.reasoningEffortsDirty,
  };
}

export function reasoningEffortsPatch(dirty: boolean, current: ReasoningEffort[]) {
  if (!dirty) return {};
  return { reasoningEfforts: REASONING_EFFORTS.filter((effort) => current.includes(effort)) };
}
