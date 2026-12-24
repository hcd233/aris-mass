import { AGENT_TASK_REASONS, type AgentEvent } from "../types";

// 一条回放记录不会超过 CLI 整批事件的编码上限。
const maxLineBytes = 256 * 1024;

function validID(value: unknown): boolean {
  return typeof value === "string" && value.trim() !== "" && !/\p{Cc}/u.test(value);
}

function validText(value: unknown): boolean {
  return typeof value === "string" && value.length > 0;
}

function validTime(value: unknown): boolean {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

function isAgentEvent(value: unknown, taskId: string): value is AgentEvent {
  if (!value || typeof value !== "object") return false;
  const event = value as AgentEvent;
  if (event.taskId !== taskId || !Number.isSafeInteger(event.seq) || event.seq < 1) return false;
  switch (event.type) {
    case "history":
      return (
        (event.before === null || (validID(event.before) && !/[/\\:]/.test(event.before))) &&
        Array.isArray(event.messages) &&
        event.messages.every(
          (message) =>
            validID(message?.messageId) &&
            (message.role === "user" || message.role === "assistant") &&
            validText(message.text) &&
            validTime(message.createdAt),
        )
      );
    case "user":
      return validID(event.messageId) && validText(event.text) && validTime(event.createdAt);
    case "delta":
      return validID(event.messageId) && validText(event.text);
    case "tool":
      return (
        validID(event.toolId) &&
        typeof event.name === "string" &&
        /^[a-zA-Z0-9_.-]{1,128}$/.test(event.name) &&
        ["started", "finished", "failed"].includes(event.phase)
      );
    case "bound":
    case "done":
      return (
        typeof event.sessionId === "string" &&
        /^[0-9a-f]{64}$/.test(event.sessionId) &&
        (event.title === undefined || validID(event.title))
      );
    case "error":
      return AGENT_TASK_REASONS.includes(event.reason);
    default:
      return false;
  }
}

function parseLine(line: string, taskId: string): AgentEvent {
  let value: unknown;
  try {
    value = JSON.parse(line);
  } catch {
    // 解析器生成的 SyntaxError 可能带有原始消息片段。
    throw new Error("Invalid agent event JSON");
  }
  if (!isAgentEvent(value, taskId)) throw new Error("Invalid agent event");
  return value;
}

export async function* decodeAgentStream(
  body: ReadableStream<Uint8Array>,
  taskId: string,
  signal: AbortSignal,
): AsyncIterable<AgentEvent> {
  const reader = body.getReader();
  const cancel = () => {
    void reader.cancel().catch(() => {});
  };
  signal.addEventListener("abort", cancel, { once: true });
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let line = "";
  let bytes = 0;
  try {
    signal.throwIfAborted();
    while (true) {
      const { done, value } = await reader.read();
      signal.throwIfAborted();
      if (done) {
        if (bytes) throw new Error("Incomplete agent event");
        return;
      }
      for (let start = 0; start < value.length;) {
        const lf = value.indexOf(10, start);
        const chunk = value.subarray(start, lf < 0 ? value.length : lf);
        bytes += chunk.length;
        if (bytes > maxLineBytes) throw new Error("Agent event exceeds byte limit");
        line += decoder.decode(chunk, { stream: lf < 0 });
        if (lf < 0) break;
        if (line.trim()) {
          yield parseLine(line, taskId);
          signal.throwIfAborted();
        }
        line = "";
        bytes = 0;
        start = lf + 1;
      }
    }
  } finally {
    signal.removeEventListener("abort", cancel);
    cancel();
    reader.releaseLock();
  }
}
