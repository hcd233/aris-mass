import type {
  AgentEvent,
  AgentMessage,
  AgentMessageBody,
  AgentPart,
  AgentTarget,
  AgentTaskInput,
  AgentTaskReason,
  AgentTaskSummary,
} from "@/lib/types";
import { validDetail } from "@/lib/api/agent-stream";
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
  assistants: ({ messageId: string } & AgentMessageBody)[];
  requestedModelKey?: string;
  route?: { taskId: string; modelKey?: string; routedModel: string };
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
    requestedModelKey: "modelKey" in task ? task.modelKey : undefined,
    // 回读本轮落盘历史不丢改派标注；不把它当成下一轮的偏好。
    route: task.action === "history" ? prior?.route : undefined,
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

function updateAssistant(
  state: TranscriptState,
  event: Extract<AgentEvent, { type: "delta" | "part" }>,
) {
  const { messageId } = event;
  if (messageId === state.user?.messageId) throw new Error("Invalid agent assistant ID");
  const assistants = state.assistants.slice();
  const index = assistants.findIndex((m) => m.messageId === messageId);
  const prior = assistants[index];
  const position = index < 0 ? assistants.length : index;
  // 旧纯文本路径不改变形状；首个结构块出现时，delta 属于同 ID 的首段正文。
  if (event.type === "delta" && !prior?.parts) {
    assistants[position] = { messageId, text: (prior?.text ?? "") + event.text };
    return assistants;
  }
  const parts: AgentPart[] = prior?.parts?.slice() ?? [];
  if (prior?.text) parts.push({ id: messageId, type: "text", text: prior.text });
  const part: AgentPart =
    event.type === "delta" ? { id: messageId, type: "text", text: event.text } : event.part;
  // 连续增量通常追加到末块；工具更新或跨块回写仍按 ID 定位。
  const tail = parts.length - 1;
  const slot = parts[tail]?.id === part.id ? tail : parts.findIndex((p) => p.id === part.id);
  const old = parts[slot];
  if (
    old &&
    (old.type !== part.type ||
      (old.type === "tool" && part.type === "tool" && old.callId !== part.callId))
  ) {
    throw new Error("Agent part identity changed");
  }
  // put 是完整快照，包括省略 output 的撤销；不能与旧对象浅合并。
  let updated = part;
  if (event.type === "delta" || event.op === "append") {
    if (part.type === "tool" || old?.type === "tool") throw new Error("Invalid tool append");
    if (old) updated = { ...old, ...part, text: old.text + part.text };
  }
  if (updated.type === "reasoning" && !validDetail(updated.text))
    throw new Error("Agent reasoning exceeds byte limit");
  parts[slot < 0 ? parts.length : slot] = updated;
  assistants[position] = { messageId, parts };
  return assistants;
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
    case "delta":
    case "part":
      next.assistants = updateAssistant(state, event);
      break;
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
  if ((event.type === "done" || event.type === "error") && event.routedModel) {
    next.route = {
      taskId: state.taskId,
      modelKey: state.requestedModelKey,
      routedModel: event.routedModel,
    };
  }
  next.lastAppliedSeq = event.seq;
  return next;
}
