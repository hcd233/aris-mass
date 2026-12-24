"use client";

/**
 * Chat message entry point — role dispatch + re-exports.
 *
 * Rendering is delegated to per-role components:
 *  - user-message.tsx      (warm rounded bubble, no text label)
 *  - assistant-message.tsx (avatar + time below, no text label)
 *  - system-message.tsx    (retains "System" label, no avatar)
 *
 * Tool-result messages (role="tool" or role="user" with tool_call_id)
 * are skipped here — they're inlined into the matched ToolCalls row.
 */

import type { AgentHarness, MessageItem } from "@/lib/types";
import { formatClockTime } from "@/lib/utils";
import { extractContent, type ToolResultInfo } from "./content-extract";
import { isToolResultMessage } from "./transcript-groups";
import { UserMessage } from "./user-message";
import { AssistantMessage } from "./assistant-message";
import { SystemMessage } from "./system-message";

export { buildToolResultsByID } from "./content-extract";

interface ChatMessageProps {
  message: MessageItem;
  assistantHarness?: AgentHarness;
  toolResultsByID: Record<string, ToolResultInfo>;
}

export function ChatMessage({ message, toolResultsByID, assistantHarness }: ChatMessageProps) {
  const { role } = message.message;

  if (isToolResultMessage(message)) return null;

  if (role === "user") {
    return <UserMessage message={message} />;
  }

  if (role === "system") {
    const { text } = extractContent(message.message.content);
    const time = formatClockTime(message.createdAt);
    return <SystemMessage text={text} time={time} />;
  }

  return (
    <AssistantMessage
      message={message}
      toolResultsByID={toolResultsByID}
      assistantHarness={assistantHarness}
    />
  );
}
