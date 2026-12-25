import type {
  AgentCatalogPage,
  AgentModelChoice,
  AgentModelOption,
  AgentSession,
} from "@/lib/types";

export function chooseModel(model: AgentModelOption, previous?: string): AgentModelChoice {
  const effort = previous && model.efforts.includes(previous) ? previous : model.defaultEffort;
  return { modelKey: model.key, ...(effort && { effort }) };
}

export function modelOptions(models: AgentModelOption[], query: string) {
  const names = models.map((m) => (m.provider ? `${m.name} · ${m.provider}` : m.name));
  const counts = new Map<string, number>();
  for (const name of names) counts.set(name, (counts.get(name) ?? 0) + 1);
  const term = query.trim().toLowerCase();
  return models.flatMap((model, i) => {
    const name = names[i];
    if (!name.toLowerCase().includes(term)) return [];
    const label = counts.get(name) === 1 ? name : `${name} · ${model.key}`;
    return [{ model, label }];
  });
}

export interface ModelState {
  modelChoice?: AgentModelChoice;
  modelIssue?:
    "no_models" | "missing_model" | "missing_effort" | "unavailable_model" | "unavailable_effort";
}

// 目录中的无档位与用户刚刚主动选择「档位跟随本机」不同，前者不能猜测历史设置。
export function resolveModel(
  catalog: Pick<AgentCatalogPage, "models" | "modelSelection">,
  session: Pick<AgentSession, "modelKey" | "effort" | "followNative" | "nativeEffort"> | undefined,
  draft?: AgentModelChoice,
  protocolVersion?: number,
): ModelState {
  const { modelKey, effort, followNative } = session ?? {};
  const modelChoice =
    draft ??
    (followNative
      ? { followNative: true }
      : modelKey
        ? { modelKey, ...(effort && { effort }) }
        : undefined);
  const models = catalog.modelSelection ? (catalog.models ?? []) : undefined;
  // v1 不接受任何设置；仅在有 v2 注册或选模目录证明时发送显式跟随。
  if (modelChoice?.followNative && !models && protocolVersion !== 2)
    return { modelChoice: undefined, modelIssue: undefined };
  let modelIssue: ModelState["modelIssue"];
  if (models && !models.length) modelIssue = "no_models";
  else if (modelChoice?.modelKey) {
    const model = models?.find((m) => m.key === modelChoice.modelKey);
    if (!model) modelIssue = "unavailable_model";
    else if (modelChoice.effort && !model.efforts.includes(modelChoice.effort))
      modelIssue = "unavailable_effort";
    else if (!draft && !session?.nativeEffort && !modelChoice.effort && model.efforts.length)
      modelIssue = "missing_effort";
  } else if (models && session && !modelChoice) modelIssue = "missing_model";
  return { modelChoice, modelIssue };
}
