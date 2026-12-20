import type { ModelListItem } from "@/lib/types";

export const model: ModelListItem = {
  id: 7,
  alias: "chat",
  modelId: "old",
  upstreamModel: "provider-chat",
  enabled: true,
  contextLength: 8192,
  maxOutputTokens: 1024,
  capabilities: ["image", "text"],
  reasoningEfforts: ["high"],
  pricing: { currency: "USD" },
  priority: -1,
  weight: 3,
  createdAt: "",
  updatedAt: "",
};
