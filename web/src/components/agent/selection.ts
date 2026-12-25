import { agentPendingKeys, agentPendingPrefix, agentSelectionKey } from "@/lib/agent-selection";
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

export function readSelection(userId: number) {
  let selection = emptySelection;
  const pending = new Set<string>();
  try {
    const prefix = agentPendingPrefix(userId);
    for (const key of agentPendingKeys(userId)) {
      const id = key.slice(prefix.length);
      if (isId(id)) pending.add(id);
    }
    const value = JSON.parse(localStorage.getItem(agentSelectionKey(userId)) ?? "null");
    if (value) {
      selection = selectionIds(value);
      if (Array.isArray(value.pendingTaskIds)) {
        // 旧版与选择共用一个键。先迁完所有 ID，存储失败时保留原记录。
        const legacy = value.pendingTaskIds.filter(isId);
        for (const id of legacy) pending.add(id);
        for (const id of legacy) localStorage.setItem(prefix + id, id);
        saveSelection(userId, selection);
      }
    }
  } catch {
    // 损坏的选择不影响单独保存的待核实任务。
  }
  return { selection, pendingTaskIds: [...pending] };
}

export function saveSelection(userId: number, selection: AgentSelection) {
  try {
    localStorage.setItem(agentSelectionKey(userId), JSON.stringify(selectionIds(selection)));
  } catch {
    // 存储不可用时仍可以在本页继续读取。
  }
}

// 每个任务独占一个键。另一页切换选择、确认其他任务时都不必读改写整张表。
export function savePending(userId: number, taskId: string, pending: boolean) {
  if (!isId(taskId)) return;
  const key = agentPendingPrefix(userId) + taskId;
  try {
    if (pending) localStorage.setItem(key, taskId);
    else localStorage.removeItem(key);
  } catch {
    // 禁用存储时仍在本页内存核对。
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
