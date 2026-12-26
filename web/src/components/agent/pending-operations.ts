import { api } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import type { AgentSelection, AgentTarget, AgentTaskInput, AgentTaskSummary } from "@/lib/types";
import { canSubmit } from "./catalog";
import { errorCode, isGeneration, isRunning, matchesTask, waitForRetry } from "./recovery";
import { sameTarget, savePending, targetKey, type PendingLocator } from "./selection";
import type { AgentSessionView } from "./use-agent-session";

// 重开后只能从摘要恢复操作及目标，没有重命名时输入的标题。
export type Management = AgentTarget & {
  action: "rename" | "archive";
  taskId: string;
  title?: string;
};
export type PendingInput = AgentTaskInput | Management;
type Pending = (PendingInput & { historyUpdatedAt?: string }) | PendingLocator;

export function pendingReason(error: unknown) {
  return errorCode(error) === BusinessErrorCode.NotFound ? "inspect" : "verifying";
}

function otherRow(selection: AgentSelection, input: Pending) {
  if (!input.action) return false;
  return input.action === "create"
    ? selection.taskId !== input.taskId
    : !sameTarget(selection, input);
}

export function checkReceipt(input: PendingInput, task: AgentTaskSummary) {
  const expected = { ...input, sessionId: input.action === "create" ? null : input.sessionId };
  if (task.action !== input.action || !matchesTask(expected, task))
    throw new Error("Agent task target changed");
}

export async function waitForShortTask(task: AgentTaskSummary, signal: AbortSignal) {
  while (isRunning(task)) {
    await waitForRetry(signal, 1000);
    const next = await api.getAgentTask(task.taskId, signal);
    signal.throwIfAborted();
    if (
      next.action !== task.action ||
      !matchesTask({ ...task, sessionId: task.sessionId ?? null }, next)
    )
      throw new Error("Agent task target changed");
    task = next;
  }
  return task;
}

interface PendingEffects {
  isCurrent(): boolean;
  issue(target: AgentTarget, reason: "verifying" | "inspect", error?: unknown): void;
  resolved(task: AgentTaskSummary, input?: PendingInput): void;
  refreshMachines(): Promise<boolean>;
}

/** 原请求只留在标签页内存中。重开时按设备核实原 ID，归档行消失时仍保留其定位。 */
export function createPendingOperations(userId: number, effects: PendingEffects) {
  const operations = new Map<string, Pending>();
  const submissions = new Map<
    string,
    { taskId: string; action: AgentTaskInput["action"]; request: Promise<void> }
  >();
  let inspectId: string | undefined;

  function reset() {
    submissions.clear();
    inspectId = undefined;
  }

  function pendingCreate(selection: AgentSelection) {
    for (const input of operations.values()) {
      if (input?.action === "create" && sameTarget(selection, { ...input, sessionId: null }))
        return input.taskId;
    }
    return null;
  }

  function submit(view: AgentSessionView, input: AgentTaskInput, run: () => Promise<void>) {
    const selected = input.action === "create" ? { ...view.selection, taskId: null } : input;
    const key = targetKey(selected);
    const existing = submissions.get(key);
    if (existing) {
      return existing.action === input.action
        ? existing.request
        : Promise.reject(new Error("Agent target busy"));
    }
    for (const operation of operations.values()) {
      if (
        operation.action &&
        operation.action !== "history" &&
        operation.action !== "create" &&
        sameTarget(operation, selected)
      )
        return Promise.reject(new Error("busy"));
    }
    if (!effects.isCurrent() || !canSubmit(view, input))
      return Promise.reject(new Error("Agent target unavailable"));
    const request = run().finally(() => {
      if (submissions.get(key)?.request === request) submissions.delete(key);
    });
    submissions.set(key, { taskId: input.taskId, action: input.action, request });
    return request;
  }

  function restore(saved?: ReadonlyMap<string, PendingLocator>) {
    operations.clear();
    saved?.forEach((locator, id) => operations.set(id, locator));
  }

  function record(input: AgentTaskInput, historyUpdatedAt?: string) {
    operations.set(
      input.taskId,
      input.action === "history" ? { ...input, historyUpdatedAt } : input,
    );
    // 历史只在本页携带原窗口核实；重开走最新生成和原生历史，不跨页阻塞写入。
    if (input.action !== "history" && effects.isCurrent())
      savePending(
        userId,
        input.taskId,
        input.machineId,
        input.action === "archive" ? input : undefined,
      );
  }

  function complete(id: string) {
    const input = operations.get(id);
    if (inspectId === id) inspectId = undefined;
    if (operations.delete(id) && input?.action !== "history" && effects.isCurrent())
      savePending(userId, id, null);
    return input?.action ? input : undefined;
  }

  async function query(id: string, signal: AbortSignal, selected = true) {
    try {
      const task = await api.getAgentTask(id, signal);
      signal.throwIfAborted();
      if (inspectId === id) inspectId = undefined;
      return task;
    } catch (error) {
      signal.throwIfAborted();
      if (selected && errorCode(error) === BusinessErrorCode.NotFound) inspectId ??= id;
      throw error;
    }
  }

  // 其他行每次刷新只查一次原 ID。即使请求一直挂起也不阻塞当前目标的读写。
  async function verifyOtherRow(input: PendingInput, signal: AbortSignal) {
    try {
      const task = await query(input.taskId, signal, false);
      if (signal.aborted || operations.get(input.taskId) !== input) return;
      checkReceipt(input, task);
      if ((input.action === "rename" || input.action === "archive") && isRunning(task)) {
        effects.issue(input, "verifying");
        return;
      }
      complete(input.taskId);
      effects.resolved(task, input);
    } catch (error) {
      if (signal.aborted || operations.get(input.taskId) !== input) return;
      if (input.action === "history") {
        // 切走已丢失翻页窗口。只读任务查无结果时，无需人工核对本机写入。
        if (errorCode(error) === BusinessErrorCode.NotFound) complete(input.taskId);
      } else if (input.action !== "create") effects.issue(input, pendingReason(error), error);
      if (errorCode(error) === BusinessErrorCode.ResourceLocked) await effects.refreshMachines();
    }
  }

  function pendingHere(id: string, view: AgentSessionView): Pending | undefined {
    const input = operations.get(id);
    if (!input) return;
    if (input.machineId) return input.machineId === view.selection.machineId ? input : undefined;
    // 旧记录没有设备归属。只信在线设备的活动摘要，否则须等所有设备上线才能查证。
    const active = view.machines.find(
      (m) => m.online && m.activeTasks.some((t) => t.taskId === id && t.machineId === m.machineId),
    );
    if (!active) return view.machines.every((m) => m.online) ? input : undefined;
    const known = { machineId: active.machineId };
    operations.set(id, known);
    if (effects.isCurrent()) savePending(userId, id, known.machineId);
    return active.machineId === view.selection.machineId ? known : undefined;
  }

  async function verify(view: AgentSessionView, following: boolean, signal: AbortSignal) {
    const posting = new Set(Array.from(submissions.values(), (s) => s.taskId));
    let verified: AgentTaskSummary | undefined;
    let history: { task: AgentTaskSummary; input: AgentTaskInput; updatedAt?: string } | undefined;
    let resetHistory = false;
    // 只有仍可核实的人工确认才能独占刷新，其他设备的 ID 继续保留。
    if (inspectId && !pendingHere(inspectId, view)) inspectId = undefined;
    const inspecting = inspectId;
    for (const id of [...operations.keys()]) {
      if (posting.has(id) || (inspecting && id !== inspecting)) continue;
      const input = pendingHere(id, view);
      if (!input) continue;
      if (input.action && otherRow(view.selection, input)) {
        void verifyOtherRow(input, signal);
        continue;
      }
      if (following) continue;
      let task = await query(id, signal);
      signal.throwIfAborted();
      if (input.machineId && input.machineId !== task.machineId)
        throw new Error("Agent task target changed");
      if (input.action) checkReceipt(input, task);
      const selected = matchesTask(view.selection, task);
      if (!input.action && isRunning(task)) {
        const { machineId, harness, workspaceId, sessionId, action } = task;
        if (sessionId && (action === "rename" || action === "archive")) {
          const operation = { machineId, harness, workspaceId, sessionId, action, taskId: id };
          operations.set(id, operation);
          if (effects.isCurrent()) savePending(userId, id, machineId);
          if (!selected) {
            effects.issue(operation, "verifying");
            continue;
          }
        }
      }
      if (task.action === "history" && selected) {
        // 摘要没有 before。失去原请求或翻页窗口后，只能重新定位最新一页。
        if (
          input?.action === "history" &&
          (input.before === undefined || input.before === view.transcript?.before)
        ) {
          history = { task, input, updatedAt: input.historyUpdatedAt };
          continue;
        }
        resetHistory = true;
      }
      if (!isGeneration(task) && (selected || task.action !== "history")) {
        task = await waitForShortTask(task, signal);
        signal.throwIfAborted();
      }
      complete(id);
      if (
        isGeneration(task) &&
        selected &&
        (!view.selection.taskId || id === view.selection.taskId)
      ) {
        verified = task;
      }
      effects.resolved(task, input.action ? input : undefined);
      signal.throwIfAborted();
    }
    return { verified, history, resetHistory };
  }

  return {
    get size() {
      return operations.size;
    },
    get inspectId() {
      return inspectId;
    },
    has: (id: string) => operations.has(id),
    reset,
    pendingCreate,
    submit,
    hasCurrent: (selection: AgentSelection) =>
      (inspectId && operations.has(inspectId)) ||
      [...operations.values()].some(
        (input) => input.machineId === selection.machineId && !otherRow(selection, input),
      ),
    restore,
    record,
    complete,
    query,
    verify,
  };
}
