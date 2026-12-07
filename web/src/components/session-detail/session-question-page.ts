import type { MessageItem, SessionQuestionItem } from "@/lib/types";

export const SESSION_MESSAGE_PAGE_SIZE = 50;

export type SessionMessagePage = { messages: MessageItem[]; total: number };
export type FetchSessionMessagePage = (
  page: number,
  signal: AbortSignal,
) => Promise<SessionMessagePage>;

export function isQuestionMessage(message: MessageItem, question: SessionQuestionItem) {
  return (
    message.id === question.messageId &&
    message.messageIndex === question.messageIndex &&
    message.message?.role === "user" &&
    !message.message.tool_call_id
  );
}

export async function loadQuestionPage(
  question: SessionQuestionItem,
  fetchPage: FetchSessionMessagePage,
  signal: AbortSignal,
) {
  const page = Math.floor(question.messageIndex / SESSION_MESSAGE_PAGE_SIZE) + 1;
  const result = await fetchPage(page, signal);
  if (!result.messages.some((message) => isQuestionMessage(message, question))) {
    throw new Error("Question is not in the requested page");
  }
  return { page, ...result };
}
