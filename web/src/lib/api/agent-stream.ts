import { AGENT_TASK_REASONS, type AgentEvent, type AgentMessage, type AgentPart } from "../types";
import { only, record, validID, validModelName, validTime, validTitle } from "./agent-wire";

// 一条回放记录不会超过 CLI 整批事件的编码上限。
const maxLineBytes = 256 * 1024;

const encoder = new TextEncoder();

function validText(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && !/\p{Cs}/u.test(value);
}

function optionalFlag(value: unknown) {
  return value === undefined || typeof value === "boolean";
}

function validTool({ name, phase }: Record<string, unknown>) {
  return (
    typeof name === "string" &&
    /^[a-zA-Z0-9_.-]{1,128}$/.test(name) &&
    (phase === "started" || phase === "finished" || phase === "failed")
  );
}

export function validDetail(value: unknown) {
  return (
    value === undefined ||
    (typeof value === "string" &&
      !/\p{Cs}/u.test(value) &&
      encoder.encode(value).length <= 16 * 1024)
  );
}

function validPart(value: unknown): value is AgentPart {
  if (!record(value) || !validID(value.id)) return false;
  switch (value.type) {
    case "text":
      return only(value, "type", "id", "text") && validText(value.text);
    case "reasoning":
      return (
        only(value, "type", "id", "text", "summary", "truncated") &&
        validText(value.text) &&
        validDetail(value.text) &&
        optionalFlag(value.summary) &&
        optionalFlag(value.truncated)
      );
    case "tool":
      return (
        only(
          value,
          "type",
          "id",
          "callId",
          "name",
          "phase",
          "input",
          "output",
          "truncated",
          "redacted",
        ) &&
        validID(value.callId) &&
        validTool(value) &&
        (value.phase !== "started" || value.output === undefined) &&
        validDetail(value.input) &&
        validDetail(value.output) &&
        optionalFlag(value.truncated) &&
        optionalFlag(value.redacted)
      );
    default:
      return false;
  }
}

function validMessage(value: unknown): value is AgentMessage {
  if (
    !record(value) ||
    !only(value, "messageId", "role", "createdAt", "text", "parts") ||
    !validID(value.messageId) ||
    !validTime(value.createdAt) ||
    (value.role !== "user" && value.role !== "assistant")
  )
    return false;
  const { parts, text } = value;
  if (parts === undefined) return validText(text);
  return (
    text === undefined &&
    Array.isArray(parts) &&
    parts.length > 0 &&
    parts.every((p) => validPart(p) && (value.role === "assistant" || p.type === "text")) &&
    new Set(parts.map((p) => p.id)).size === parts.length
  );
}

function isAgentEvent(value: unknown, taskId: string): value is AgentEvent {
  if (
    !record(value) ||
    value.taskId !== taskId ||
    typeof value.seq !== "number" ||
    !Number.isSafeInteger(value.seq) ||
    value.seq < 1
  )
    return false;
  const fields = (...keys: string[]) => only(value, "taskId", "seq", "type", ...keys);
  switch (value.type) {
    case "history": {
      const { messages, before } = value;
      return (
        fields("messages", "before") &&
        (before === null || (validID(before) && !/[/\\:]/.test(before))) &&
        Array.isArray(messages) &&
        messages.length <= 50 &&
        messages.every(validMessage) &&
        new Set(messages.map((m) => m.messageId)).size === messages.length &&
        encoder.encode(JSON.stringify({ type: value.type, seq: value.seq, messages, before }))
          .length <=
          128 * 1024
      );
    }
    case "user":
      return (
        fields("messageId", "text", "createdAt") &&
        validID(value.messageId) &&
        validTime(value.createdAt) &&
        validText(value.text) &&
        !!value.text.trim() &&
        encoder.encode(value.text).length <= 64 * 1024
      );
    case "delta":
      return fields("messageId", "text") && validID(value.messageId) && validText(value.text);
    case "part":
      return (
        fields("messageId", "op", "part") &&
        validID(value.messageId) &&
        validPart(value.part) &&
        (value.op === "put" || (value.op === "append" && value.part.type !== "tool"))
      );
    case "tool":
      return fields("toolId", "name", "phase") && validID(value.toolId) && validTool(value);
    case "bound":
    case "done":
      return (
        (value.type === "bound"
          ? fields("sessionId", "title")
          : fields("sessionId", "title", "routedModel")) &&
        typeof value.sessionId === "string" &&
        /^[0-9a-f]{64}$/.test(value.sessionId) &&
        (value.title === undefined || validTitle(value.title)) &&
        (value.routedModel === undefined || validModelName(value.routedModel))
      );
    case "error":
      return (
        fields("reason", "routedModel") &&
        AGENT_TASK_REASONS.some((r) => r === value.reason) &&
        (value.routedModel === undefined || validModelName(value.routedModel))
      );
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
