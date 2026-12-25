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

function pendingValue(taskId: string, machineId: string | null) {
  return machineId ? JSON.stringify({ taskId, machineId }) : taskId;
}

export function readSelection(userId: number) {
  let selection = emptySelection;
  const pending = new Map<string, string | null>();
  try {
    const prefix = agentPendingPrefix(userId);
    for (const key of agentPendingKeys(userId)) {
      const id = key.slice(prefix.length);
      const value = localStorage.getItem(key);
      if (!isId(id) || value === null) continue;
      // 旧版独立键只保存任务 ID；损坏的归属不能让其他任务丢失，也不能猜设备。
      pending.set(id, null);
      if (value === id) continue;
      try {
        const saved = JSON.parse(value);
        if (saved?.taskId === id && isId(saved.machineId)) pending.set(id, saved.machineId);
      } catch {
        // 只保留可从键名确认的 ID。
      }
    }
    const value = JSON.parse(localStorage.getItem(agentSelectionKey(userId)) ?? "null");
    if (value) {
      selection = selectionIds(value);
      if (Array.isArray(value.pendingTaskIds)) {
        // 先迁完与选择共用键的旧记录，存储失败时保留原记录。
        const legacy = value.pendingTaskIds.filter(isId);
        for (const id of legacy) {
          const owner = value.pendingMachines?.[id];
          pending.set(id, pending.get(id) ?? (isId(owner) ? owner : null));
        }
        for (const id of legacy)
          localStorage.setItem(prefix + id, pendingValue(id, pending.get(id)!));
        saveSelection(userId, selection);
      }
    }
  } catch {
    // 损坏的选择不影响单独保存的待核实任务。
  }
  return { selection, pending };
}

export function saveSelection(userId: number, selection: AgentSelection) {
  try {
    localStorage.setItem(agentSelectionKey(userId), JSON.stringify(selectionIds(selection)));
  } catch {
    // 存储不可用时仍可以在本页继续读取。
  }
}

// 每个任务独占一个键。另一页切换选择、确认其他任务时都不必读改写整张表。
export function savePending(userId: number, taskId: string, machineId: string | null) {
  if (!isId(taskId)) return;
  const key = agentPendingPrefix(userId) + taskId;
  try {
    if (machineId) localStorage.setItem(key, pendingValue(taskId, machineId));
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
