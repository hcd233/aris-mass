import { api, ApiError } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import type {
  AgentCatalogPage,
  AgentHarnessSummary,
  AgentMachine,
  AgentSelection,
  AgentTaskInput,
} from "@/lib/types";
import { sameTarget } from "./selection";
import type { AgentSessionView } from "./use-agent-session";

export type AgentCatalog = Omit<AgentCatalogPage, "part" | "parts">;

export function selectedMachine(machines: AgentMachine[], selection: AgentSelection) {
  const machine = machines.find((m) => m.machineId === selection.machineId);
  const harness = machine?.harnesses.find((h) => h.harness === selection.harness);
  return { machine, harness };
}

/** 所有页都通过同一快照校验后才发布。 */
export async function loadCatalog(
  machineId: string,
  summary: AgentHarnessSummary,
  signal: AbortSignal,
): Promise<AgentCatalog> {
  const { harness, catalogId, parts } = summary;
  const catalog: AgentCatalog = { catalogId, workspaces: [], sessions: [] };
  for (let part = 0; part < parts; part++) {
    const page = await api.getAgentCatalog({ machineId, harness, catalogId, part }, signal);
    signal.throwIfAborted();
    if (page.catalogId !== catalogId || page.part !== part || page.parts !== parts) {
      throw new ApiError(
        200,
        JSON.stringify({ error: { code: BusinessErrorCode.ResourceLocked } }),
      );
    }
    catalog.workspaces.push(...page.workspaces);
    catalog.sessions.push(...page.sessions);
  }
  return catalog;
}

export function canSubmit(view: AgentSessionView, input: AgentTaskInput): boolean {
  const { machine, harness } = selectedMachine(view.machines, view.selection);
  const { catalog, selection } = view;
  if (
    !machine?.online ||
    !harness ||
    harness.status !== "ready" ||
    input.machineId !== machine.machineId ||
    input.harness !== harness.harness ||
    view.catalogStatus !== "ready" ||
    !catalog ||
    catalog.catalogId !== harness.catalogId ||
    !harness.capabilities?.includes(input.action)
  )
    return false;

  const workspace = catalog.workspaces.find((w) => w.workspaceId === input.workspaceId);
  if (!workspace) return false;
  if (input.action === "create") {
    return (
      workspace.available &&
      selection.workspaceId === input.workspaceId &&
      !selection.sessionId &&
      !selection.taskId &&
      !view.busy
    );
  }
  const current = sameTarget(selection, input);
  if ((input.action === "send" || input.action === "history") && !current) return false;
  if (
    input.action === "history" &&
    input.before !== undefined &&
    (input.before !== view.transcript?.before || view.transcript.taskId === selection.taskId)
  )
    return false;
  if (current && view.busy) return false;
  if (
    machine.activeTasks.some(
      (t) =>
        t.harness === input.harness &&
        t.workspaceId === input.workspaceId &&
        t.sessionId === input.sessionId,
    )
  )
    return false;
  const session = catalog.sessions.find(
    (s) => s.workspaceId === input.workspaceId && s.sessionId === input.sessionId,
  );
  if (!session?.capabilities?.includes(input.action)) return false;
  return input.action === "history" || (workspace.available && !session.busy);
}
