import { agentSelectionKey } from "@/lib/agent-selection";
import type { AgentSelection, AgentTarget } from "@/lib/types";

export const emptySelection: AgentSelection = {
  machineId: null,
  harness: null,
  workspaceId: null,
  sessionId: null,
  taskId: null,
};

function isId(value: unknown): value is string {
  return typeof value === "string" && value.trim() !== "" && !/[\\/\p{Cc}]/u.test(value);
}

export function selectionIds(value: AgentSelection): AgentSelection {
  const { machineId, harness, workspaceId, sessionId, taskId } = value;
  if (
    !isId(machineId) ||
    (harness !== null && harness !== "codex" && harness !== "pi") ||
    (workspaceId !== null && (!harness || !isId(workspaceId))) ||
    (sessionId !== null && (!workspaceId || !isId(sessionId))) ||
    (taskId !== null && (!workspaceId || !isId(taskId)))
  )
    return emptySelection;
  return { machineId, harness, workspaceId, sessionId, taskId };
}

export function readSelection(userId: number): {
  selection: AgentSelection;
  pending: Map<string, string | null>;
} {
  try {
    const value = JSON.parse(localStorage.getItem(agentSelectionKey(userId)) ?? "null");
    if (value) {
      const selection = selectionIds(value);
      const pending = new Map<string, string | null>();
      if (Array.isArray(value.pendingTaskIds)) {
        for (const id of value.pendingTaskIds) {
          const machineId = value.pendingMachines?.[id];
          if (isId(id)) pending.set(id, isId(machineId) ? machineId : null);
        }
      }
      return { selection, pending };
    }
  } catch {
    // 版本损坏或浏览器禁止读取时从头选择。
  }
  return { selection: emptySelection, pending: new Map() };
}

export function saveSelection(
  userId: number,
  selection: AgentSelection,
  pending: ReadonlyMap<string, { machineId: string | null }>,
) {
  try {
    const ids = selectionIds(selection);
    // 当前选择可能已切换，所有已知归属都要随 ID 保存。旧记录未核实前不猜设备。
    const pendingMachines = Object.fromEntries(
      [...pending].flatMap(([id, input]) => (input.machineId ? [[id, input.machineId]] : [])),
    );
    localStorage.setItem(
      agentSelectionKey(userId),
      JSON.stringify(
        pending.size ? { ...ids, pendingTaskIds: [...pending.keys()], pendingMachines } : ids,
      ),
    );
  } catch {
    // 存储不可用时仍可以在本页继续读取。
  }
}

export function asTarget({
  machineId,
  harness,
  workspaceId,
  sessionId,
}: AgentSelection): AgentTarget | null {
  return machineId && harness && workspaceId && sessionId
    ? { machineId, harness, workspaceId, sessionId }
    : null;
}

export function targetKey({ machineId, harness, workspaceId, sessionId, taskId }: AgentSelection) {
  return JSON.stringify([machineId, harness, workspaceId, sessionId, sessionId ? null : taskId]);
}

export function sameTarget(a: AgentSelection, b: AgentTarget | AgentSelection) {
  return (
    a.machineId === b.machineId &&
    a.harness === b.harness &&
    a.workspaceId === b.workspaceId &&
    a.sessionId === b.sessionId
  );
}
