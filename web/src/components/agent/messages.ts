import type { AgentMessage, MessageItem } from "@/lib/types";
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

export function toMessages(state: TranscriptState): MessageItem[] {
  const { ids, history, user, assistants } = state;
  const messages = history.map(({ role, text, createdAt }, index) => ({
    id: ids.history[index],
    modelId: "",
    createdAt,
    message: { role, content: text },
  }));
  if (user) {
    messages.push({
      id: ids.user,
      modelId: "",
      createdAt: user.createdAt ?? "",
      message: { role: "user", content: user.text },
    });
  }
  assistants.forEach(({ text }, index) => {
    messages.push({
      id: ids.next + index,
      modelId: "",
      createdAt: "",
      message: { role: "assistant", content: text },
    });
  });
  return messages;
}
