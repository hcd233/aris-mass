import { api } from "@/lib/api-client";
import type { AgentAction, AgentTaskSummary } from "@/lib/types";
import { canSubmit, selectedMachine } from "./catalog";
import {
  CatalogUnavailable,
  isRunning,
  matchesTask,
  readTask,
  resolveReplay,
  type ActiveReader,
  type RecoveryInput,
} from "./recovery";
import { asTarget } from "./selection";
import type { TranscriptState } from "./transcript";
import type { AgentSessionView } from "./use-agent-session";

/** 短操作释放后重新选取回放。已绑定目标以 latest 为准，未绑定的创建按原 ID 核对。 */
export async function lookupReplay(input: RecoveryInput, signal: AbortSignal) {
  let decision = resolveReplay(input);
  if (decision.kind === "wait" && decision.taskId) {
    const task = await api.getAgentTask(decision.taskId, signal);
    signal.throwIfAborted();
    if (isRunning(task)) return decision;
    input = { ...input, activeTasks: input.activeTasks.filter((t) => t.taskId !== task.taskId) };
    decision = resolveReplay(input);
  }
  if (decision.kind === "verify") {
    const task = await api.getAgentTask(decision.taskId, signal);
    signal.throwIfAborted();
    if (!matchesTask(input.selection, task)) throw new Error("Agent task target changed");
    return resolveReplay({ ...input, verified: task });
  }
  if (decision.kind === "latest") {
    const latest = await api.getLatestAgentTask(decision.target, signal);
    signal.throwIfAborted();
    return resolveReplay({ ...input, latest });
  }
  return decision;
}

/** 一个目标一个读者。前台刷新只替换元数据请求，离开目标才中止正在读取的流。 */
export class SessionReader {
  private readonly current = new AbortController();
  readonly signal = this.current.signal;
  private metadata?: AbortController;
  private active?: ActiveReader;
  private resume?: () => void;
  following = false;
  manualReconnect = false;
  historyRequest: "idle" | "requested" | "failed" = "idle";
  expiredTaskId: string | null = null;

  abort() {
    this.current.abort();
    this.cancelRefresh();
    this.resume = undefined;
    this.active = undefined;
  }

  cancelRefresh() {
    this.metadata?.abort();
  }

  beginRefresh() {
    this.cancelRefresh();
    this.metadata = new AbortController();
    return this.metadata.signal;
  }

  async checkActive(signal: AbortSignal) {
    const active = this.active;
    if (!active) return false;
    const summary = await api.getAgentTask(active.taskId, signal);
    if (!signal.aborted && active === this.active) active.check(summary);
    return true;
  }

  start(action: AgentAction, readOnly = false) {
    this.following = true;
    this.manualReconnect = readOnly;
    if (action === "history") this.historyRequest = "requested";
    else if (action === "send" || action === "create") this.historyRequest = "idle";
  }

  reconnect() {
    if (!this.resume) return false;
    this.resume();
    return true;
  }

  historyInput(view: AgentSessionView) {
    const target = asTarget(view.selection);
    if (!target || this.historyRequest !== "idle") return null;
    const input = { ...target, action: "history", taskId: crypto.randomUUID() } as const;
    return canSubmit({ ...view, busy: false }, input) ? input : null;
  }

  readyStatus(view: AgentSessionView): AgentSessionView["status"] {
    const { machine } = selectedMachine(view.machines, view.selection);
    if (view.selection.machineId && !machine?.online) return "offline";
    if (this.historyRequest === "failed") return "error";
    if (view.selection.sessionId && this.historyRequest === "idle" && !this.historyInput(view))
      return "readonly";
    return "idle";
  }

  read(
    task: AgentTaskSummary,
    state: TranscriptState,
    publish: (next: TranscriptState, summary: AgentTaskSummary) => void,
    statusChanged: (status: AgentSessionView["status"], traceId?: string) => void,
    verifyOnline: () => Promise<{ ready: boolean; traceId?: string }>,
  ) {
    const { signal } = this;
    const history = task.action === "history";
    return readTask({
      task,
      state,
      signal,
      observe: (active) => {
        if (!signal.aborted) this.active = active;
      },
      progress: (next, summary) => {
        publish(next, summary);
        statusChanged(history ? "history" : "following");
      },
      reconnect: async (pause, traceId) => {
        if (pause) {
          statusChanged("paused", traceId);
          await new Promise<void>((resolve, reject) => {
            const cancel = () => reject(signal.reason);
            signal.addEventListener("abort", cancel, { once: true });
            this.resume = () => {
              signal.removeEventListener("abort", cancel);
              this.resume = undefined;
              this.manualReconnect = true;
              resolve();
            };
          });
        }
        signal.throwIfAborted();
        statusChanged("reconnecting");
        // EOF 也可能是设备离线导致的断流，核实在线和目录后才读取原任务。
        if (!pause) {
          const result = await verifyOnline();
          if (!result.ready) throw new CatalogUnavailable(result.traceId);
        }
      },
    });
  }
}
