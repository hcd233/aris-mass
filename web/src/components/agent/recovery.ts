import { api, ApiError } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import type { AgentSelection, AgentTarget, AgentTaskSummary } from "@/lib/types";
import { asTarget } from "./selection";
import { applyEvent, type TranscriptState } from "./transcript";

export interface RecoveryInput {
  selection: AgentSelection;
  activeTasks: AgentTaskSummary[];
  memory?: TranscriptState | null;
  pendingTaskId?: string;
  verified?: AgentTaskSummary;
  latest?: AgentTaskSummary | null;
  canReadHistory: boolean;
}

export type ReplayDecision =
  | { kind: "verify"; taskId: string }
  | { kind: "subscribe"; task: AgentTaskSummary; after: number }
  | { kind: "latest" | "history"; target: AgentTarget }
  | { kind: "readonly" }
  | { kind: "wait"; taskId?: string };

export const isGeneration = (task: AgentTaskSummary) =>
  task.action === "create" || task.action === "send";
export const isRunning = (task: AgentTaskSummary) =>
  task.state === "queued" || task.state === "running";

export function matchesTask(selection: AgentSelection, task: AgentTaskSummary) {
  return (
    selection.machineId === task.machineId &&
    selection.harness === task.harness &&
    selection.workspaceId === task.workspaceId &&
    (selection.sessionId
      ? selection.sessionId === task.sessionId
      : task.action === "create" && selection.taskId === task.taskId)
  );
}

/** 已确认的 latest=null 禁止退回浏览器中记住的旧 ID。 */
export function resolveReplay(input: RecoveryInput): ReplayDecision {
  const { selection, memory, activeTasks, pendingTaskId, verified, latest, canReadHistory } = input;
  if (pendingTaskId) return { kind: "verify", taskId: pendingTaskId };
  const target = asTarget(selection);
  if (!target && !selection.taskId) return { kind: "wait" };
  const active = activeTasks.find((t) => isRunning(t) && matchesTask(selection, t));
  if (active && !isGeneration(active)) return { kind: "wait", taskId: active.taskId };
  if (!target && selection.taskId && !verified) return { kind: "verify", taskId: selection.taskId };
  const task = active ?? (verified && isRunning(verified) ? verified : target ? latest : verified);
  if (task && isGeneration(task) && matchesTask(selection, task)) {
    const after =
      memory?.taskId === task.taskId &&
      matchesTask({ ...memory.target, taskId: memory.taskId }, task)
        ? memory.lastAppliedSeq
        : 0;
    return { kind: "subscribe", task, after };
  }
  if (target && latest === undefined) return { kind: "latest", target };
  return target && canReadHistory ? { kind: "history", target } : { kind: "readonly" };
}

export function errorCode(error: unknown) {
  return error instanceof ApiError ? error.structured?.code : undefined;
}

export function waitForRetry(signal: AbortSignal, ms: number) {
  signal.throwIfAborted();
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", cancel);
      resolve();
    }, ms);
    function cancel() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener("abort", cancel, { once: true });
  });
}

const retrySeconds = [1, 2, 4, 8, 15];

export interface ActiveReader {
  taskId: string;
  check(summary: AgentTaskSummary): void;
}

// 目录查证失败不等于任务已过期；只传编号，不能按目录的业务码重置任务。
export class CatalogUnavailable extends Error {
  constructor(readonly traceId?: string) {
    super("Agent catalog unavailable");
  }
}

interface Reader {
  signal: AbortSignal;
  task: AgentTaskSummary;
  state: TranscriptState;
  progress: (state: TranscriptState, task: AgentTaskSummary) => void;
  reconnect: (pause: boolean, traceId?: string) => Promise<void>;
  observe: (reader: ActiveReader | undefined) => void;
}

/** EOF、缺口和非法记录都先查原任务。只有新的连续事件才能重置退避。 */
export async function readTask(reader: Reader): Promise<TranscriptState> {
  const { signal, progress, reconnect } = reader;
  let { task, state } = reader;
  let attempts = 0;
  let verify = false;
  let historyReceived = false;
  let refreshed: AgentTaskSummary | undefined;
  let lastRestartSeq = -1;
  let failedTraceId: string | undefined;
  while (true) {
    signal.throwIfAborted();
    const resumed = !!refreshed;
    const manual = verify && !resumed && attempts === retrySeconds.length;
    if (manual) {
      await reconnect(true, failedTraceId);
      attempts = 0;
    }
    if (verify) {
      try {
        // 前台替换挂起流时已按顺序核实机器及原任务，无需重复请求机器清单。
        if (!resumed) await reconnect(false);
        signal.throwIfAborted();
        const next = refreshed ?? (await api.getAgentTask(task.taskId, signal));
        refreshed = undefined;
        signal.throwIfAborted();
        if (
          next.action !== task.action ||
          !matchesTask({ ...state.target, taskId: task.taskId }, next)
        ) {
          throw new Error("Agent task target changed");
        }
        task = next;
        if (
          !isRunning(task) &&
          state.lastAppliedSeq === task.lastSeq &&
          (task.state !== "succeeded" || task.action !== "history" || historyReceived)
        ) {
          return {
            ...state,
            terminal: true,
            reason: task.state === "succeeded" ? null : (task.reason ?? "interrupted"),
          };
        }
        verify = false;
      } catch (error) {
        signal.throwIfAborted();
        if (errorCode(error) === BusinessErrorCode.NotFound) throw error;
        failedTraceId =
          error instanceof ApiError || error instanceof CatalogUnavailable
            ? error.traceId
            : undefined;
        if (errorCode(error) === BusinessErrorCode.ResourceLocked) await reconnect(false);
      }
      // 手动重连不需要再等一个退避周期。
      if ((!manual && !resumed) || verify) {
        const ms = retrySeconds[attempts++] * 1000;
        await waitForRetry(signal, Math.min(15_000, ms * (0.8 + Math.random() * 0.4)));
      }
      if (verify) continue;
    }
    // 前台发现读者落后时，仅中止这次 HTTP 读取。原迭代器退出后再从内存位置继续。
    failedTraceId = undefined;
    const restart = new AbortController();
    reader.observe({
      taskId: task.taskId,
      check(summary) {
        const { lastSeq } = summary;
        if (
          lastSeq <= lastRestartSeq ||
          lastSeq < state.lastAppliedSeq ||
          (lastSeq === state.lastAppliedSeq && isRunning(summary))
        )
          return;
        lastRestartSeq = lastSeq;
        refreshed = summary;
        restart.abort();
      },
    });
    try {
      const reading = AbortSignal.any([signal, restart.signal]);
      const stream = api.streamAgentTask(task.taskId, state.lastAppliedSeq, reading, (id) => {
        failedTraceId = id;
      });
      for await (const event of stream) {
        signal.throwIfAborted();
        if (restart.signal.aborted) break;
        const next = applyEvent(state, event);
        if (next === state) continue;
        if (next.gap) break;
        if (event.type === "history") historyReceived = true;
        if (event.type === "done" && task.action === "history" && !historyReceived) break;
        state = next;
        attempts = 0;
        if (state.terminal) return state;
        progress(state, task);
      }
    } catch (error) {
      signal.throwIfAborted();
      if (errorCode(error) === BusinessErrorCode.NotFound) throw error;
      if (restart.signal.aborted) failedTraceId = undefined;
      else if (error instanceof ApiError) failedTraceId = error.traceId;
    } finally {
      reader.observe(undefined);
    }
    verify = true;
  }
}
