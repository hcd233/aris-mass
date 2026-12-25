import type { AgentModelChoice, AgentSelection, AgentTaskInput } from "@/lib/types";
import { canSubmit } from "./catalog";
import type { AgentSessionView } from "./use-agent-session";

export const harnessNames = { codex: "Codex", pi: "Pi" };

export type ActionIntent =
  | { action: "create"; text: string; title?: string }
  | { action: "send"; text: string }
  | { action: "history"; before?: string }
  | { action: "rename"; title: string }
  | { action: "archive" };

export function isSubmitKey(event: {
  key: string;
  shiftKey: boolean;
  nativeEvent: Pick<KeyboardEvent, "isComposing" | "keyCode">;
}) {
  const { key, shiftKey, nativeEvent } = event;
  // Safari 确认候选词时可能先结束 composition，再派发 229。
  return key === "Enter" && !shiftKey && !nativeEvent.isComposing && nativeEvent.keyCode !== 229;
}

export function validTitle(value: string, original?: string) {
  const title = value.trim();
  return (
    !!title && title !== original?.trim() && !/\p{Cc}/u.test(value) && [...title].length <= 120
  );
}

const maxBytes = 64 * 1024;
const encoder = new TextEncoder();
export const tooLong = (text: string) =>
  text.length > maxBytes || encoder.encode(text).byteLength > maxBytes;

export function canSend(view: AgentSessionView) {
  const { selection, draft } = view;
  return (
    !view.busy &&
    !!draft.trim() &&
    !tooLong(draft) &&
    canSubmit(view, { ...selection, action: selection.sessionId ? "send" : "create" })
  );
}

export function buildTask(
  target: AgentSelection,
  intent: ActionIntent,
  taskId: string,
  choice?: AgentModelChoice,
): AgentTaskInput {
  const { machineId, harness, workspaceId, sessionId } = target;
  const { action } = intent;
  if (!machineId || !harness || !workspaceId || !taskId) throw new Error("Invalid agent target");
  const base = { machineId, harness, workspaceId, taskId };
  if ("text" in intent && (!intent.text.trim() || tooLong(intent.text)))
    throw new Error("Invalid agent message");
  if ("title" in intent && intent.title !== undefined && !validTitle(intent.title))
    throw new Error("Invalid agent title");
  if (action === "create") {
    if (sessionId || target.taskId) throw new Error("Agent session already started");
    return {
      ...base,
      ...choice,
      action,
      text: intent.text,
      ...(intent.title && { title: intent.title.trim() }),
    };
  }
  if (!sessionId) throw new Error("Missing agent session");
  switch (action) {
    case "send":
      return { ...base, ...choice, action, sessionId, text: intent.text };
    case "history":
      return { ...base, action, sessionId, ...(intent.before && { before: intent.before }) };
    case "rename":
      return { ...base, action, sessionId, title: intent.title.trim() };
    case "archive":
      return { ...base, action, sessionId };
  }
}
