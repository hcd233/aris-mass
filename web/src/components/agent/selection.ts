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

// 归档后目录里可能再也找不到原行。只保存其定位标识，不保存任何请求正文或标题。
export type PendingLocator =
  | { machineId: string | null; action?: never }
  | (AgentTarget & { action: "archive"; taskId: string });

function pendingValue(taskId: string, machineId: string | null, archive?: AgentTarget) {
  if (archive) {
    const { harness, workspaceId, sessionId } = archive;
    return JSON.stringify({
      taskId,
      machineId,
      harness,
      workspaceId,
      sessionId,
      action: "archive",
    });
  }
  return machineId ? JSON.stringify({ taskId, machineId }) : taskId;
}

export function readSelection(userId: number) {
  let selection = emptySelection;
  const pending = new Map<string, PendingLocator>();
  try {
    const prefix = agentPendingPrefix(userId);
    for (const key of agentPendingKeys(userId)) {
      const id = key.slice(prefix.length);
      const value = localStorage.getItem(key);
      if (!isId(id) || value === null) continue;
      // 旧版独立键只保存任务 ID；损坏的归属不能让其他任务丢失，也不能猜设备。
      pending.set(id, { machineId: null });
      if (value === id) continue;
      try {
        const saved = JSON.parse(value);
        if (saved?.taskId !== id || !isId(saved.machineId)) continue;
        const archive = saved.action === "archive" && asTarget(selectionIds(saved));
        pending.set(
          id,
          archive ? { ...archive, taskId: id, action: "archive" } : { machineId: saved.machineId },
        );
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
          if (!pending.get(id)?.machineId)
            pending.set(id, { machineId: isId(owner) ? owner : null });
        }
        for (const id of legacy) {
          const locator = pending.get(id)!;
          if (!locator.action)
            localStorage.setItem(prefix + id, pendingValue(id, locator.machineId));
        }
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
export function savePending(
  userId: number,
  taskId: string,
  machineId: string | null,
  archive?: AgentTarget,
) {
  if (!isId(taskId)) return;
  const key = agentPendingPrefix(userId) + taskId;
  try {
    if (machineId) localStorage.setItem(key, pendingValue(taskId, machineId, archive));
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
