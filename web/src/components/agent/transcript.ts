import type {
  AgentEvent,
  AgentMessage,
  AgentTarget,
  AgentTaskInput,
  AgentTaskReason,
  AgentTaskSummary,
} from "@/lib/types";
import { historyMessageIds, startMessageIds } from "./messages";

type HistoryEvent = Extract<AgentEvent, { type: "history" }>;
type Tool = Pick<Extract<AgentEvent, { type: "tool" }>, "name" | "phase">;

export interface TranscriptState {
  taskId: string;
  target: Omit<AgentTarget, "sessionId"> & { sessionId: string | null };
  lastAppliedSeq: number;
  gap: boolean;
  history: AgentMessage[];
  before: string | null;
  prepend: boolean;
  user: { messageId: string | null; text: string; createdAt: string | null } | null;
  assistants: Pick<AgentMessage, "messageId" | "text">[];
  tools: ReadonlyMap<string, Tool>;
  ids: ReturnType<typeof startMessageIds>;
  terminal: boolean;
  reason: AgentTaskReason | null;
  title: string | null;
}

/** 新任务从零回放。短断线时直接保留原状态，从 lastAppliedSeq 续读。 */
export function createTranscript(
  task: AgentTaskInput | AgentTaskSummary,
  previous?: TranscriptState | null,
): TranscriptState {
  const { taskId, machineId, harness, workspaceId } = task;
  const sessionId = "sessionId" in task ? (task.sessionId ?? null) : null;
  const same =
    previous &&
    task.action !== "create" &&
    sessionId &&
    previous.target.sessionId === sessionId &&
    previous.target.machineId === machineId &&
    previous.target.harness === harness &&
    previous.target.workspaceId === workspaceId;
  const prior = same ? previous : null;
  const cursor = task.action === "history" && "before" in task ? task.before : undefined;
  if (cursor !== undefined && cursor !== prior?.before) {
    throw new Error("Agent history cursor changed");
  }
  return {
    taskId,
    target: { machineId, harness, workspaceId, sessionId },
    lastAppliedSeq: 0,
    gap: false,
    history: prior?.history ?? [],
    before: prior?.before ?? null,
    prepend: cursor !== undefined,
    user: "text" in task ? { messageId: null, text: task.text, createdAt: null } : null,
    assistants: [],
    tools: new Map(),
    ids: startMessageIds(prior),
    terminal: false,
    reason: null,
    title: null,
  };
}

function mergeHistory(state: TranscriptState, event: HistoryEvent) {
  const { history } = state;
  const page = new Map(event.messages.map((m) => [m.messageId, m]));
  const messages = Array.from(page.values());
  if (state.prepend) {
    const overlap = history.filter((m) => page.has(m.messageId)).length;
    if (
      messages.slice(messages.length - overlap).some((m, i) => m.messageId !== history[i].messageId)
    ) {
      throw new Error("Agent history window changed");
    }
    for (const m of history) page.set(m.messageId, m);
    return { history: Array.from(page.values()), before: event.before };
  }
  // 新尾页必须与旧窗口后缀连续重叠，才可复用旧窗口的更早部分及其游标。
  const start = history.findIndex((m) => page.has(m.messageId));
  if (
    event.before &&
    start > 0 &&
    history.slice(start).every((m, i) => m.messageId === messages[i]?.messageId)
  ) {
    return { history: [...history.slice(0, start), ...messages], before: state.before };
  }
  return { history: messages, before: event.before };
}

export function applyEvent(state: TranscriptState, event: AgentEvent): TranscriptState {
  if (state.terminal || state.taskId !== event.taskId || event.seq <= state.lastAppliedSeq) {
    return state;
  }
  if (event.seq !== state.lastAppliedSeq + 1) return { ...state, gap: true };

  const next = { ...state, gap: false };
  switch (event.type) {
    case "history": {
      const { history, before } = mergeHistory(state, event);
      next.history = history;
      next.before = before;
      next.ids = historyMessageIds(state, history);
      break;
    }
    case "user":
      next.user = { messageId: event.messageId, text: event.text, createdAt: event.createdAt };
      break;
    case "delta": {
      const { messageId, text } = event;
      const index = state.assistants.findIndex((m) => m.messageId === messageId);
      next.assistants = state.assistants.slice();
      if (index === -1) next.assistants.push({ messageId, text });
      else next.assistants[index] = { messageId, text: state.assistants[index].text + text };
      break;
    }
    case "tool":
      next.tools = new Map(state.tools).set(event.toolId, { name: event.name, phase: event.phase });
      break;
    case "bound":
    case "done":
      if (event.type === "bound" && state.target.sessionId === null) {
        next.target = { ...state.target, sessionId: event.sessionId };
      }
      if (next.target.sessionId !== event.sessionId) {
        throw new Error("Agent task changed session");
      }
      next.title = event.title ?? state.title;
      next.terminal = event.type === "done";
      break;
    case "error":
      next.terminal = true;
      next.reason = event.reason;
      break;
  }
  next.lastAppliedSeq = event.seq;
  return next;
}
