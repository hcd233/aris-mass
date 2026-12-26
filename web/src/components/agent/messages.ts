import type { AgentMessage, AgentMessageBody, MessageItem } from "@/lib/types";
import type { TranscriptState } from "./transcript";

// 原生历史、当前任务的提问和按首次出现顺序排列的回复各有自己的局部 ID。
// 先为临时提问留位，send 的历史页稍后到达时也不会改变它的 ID。
export function startMessageIds(previous?: TranscriptState | null): {
  history: number[];
  user: number;
  next: number;
} {
  const user = previous ? previous.ids.next + previous.assistants.length : 0;
  return { history: previous?.ids.history ?? [], user, next: user + 1 };
}

export function historyMessageIds(state: TranscriptState, messages: AgentMessage[]) {
  const ids = new Map(state.history.map((m, index) => [m.messageId, state.ids.history[index]]));
  let next = state.ids.next;
  const history = messages.map((m) => ids.get(m.messageId) ?? next++);
  return { history, user: state.ids.user, next };
}

// 归并只替换变化的消息。弱引用不延长旧窗口寿命，终态需重新投影未完成工具。
const projected = new WeakMap<AgentMessageBody, { terminal: boolean; item: MessageItem }>();

function toMessage(
  id: number,
  role: AgentMessage["role"],
  body: AgentMessageBody,
  createdAt: string,
  terminal: boolean,
): MessageItem {
  const cached = projected.get(body);
  if (cached?.item.id === id && cached.terminal === terminal) return cached.item;
  const { text, parts } = body;
  // content 只用于提问预览、复制和旧正文；有序渲染直接使用 agentParts。
  const content = text ?? parts.map((part) => (part.type === "text" ? part.text : "")).join("");
  const item: MessageItem = { id, modelId: "", createdAt, message: { role, content } };
  if (role === "assistant" && parts) {
    item.agentParts = terminal
      ? parts.map((part) =>
          part.type === "tool" && part.phase === "started"
            ? { ...part, phase: "interrupted" }
            : part,
        )
      : parts;
  }
  projected.set(body, { terminal, item });
  return item;
}

export function messagePrefix({
  ids,
  history,
  user,
}: Pick<TranscriptState, "ids" | "history" | "user">) {
  const messages = history.map((m, i) => toMessage(ids.history[i], m.role, m, m.createdAt, true));
  if (user) messages.push(toMessage(ids.user, "user", user, user.createdAt ?? "", false));
  return messages;
}

export function toMessages(state: TranscriptState, prefix = messagePrefix(state)): MessageItem[] {
  const { ids, assistants } = state;
  const messages = prefix.slice();
  assistants.forEach((m, i) => {
    messages.push(toMessage(ids.next + i, "assistant", m, "", state.terminal));
  });
  return messages;
}
