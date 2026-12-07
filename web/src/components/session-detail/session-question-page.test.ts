import { describe, expect, it, vi } from "vitest";
import { loadQuestionPage } from "./session-question-page";
import type { MessageItem } from "@/lib/types";

function message(messageIndex: number): MessageItem {
  return {
    id: 4,
    modelId: "",
    messageIndex,
    message: { role: "user", content: "Repeated question" },
    createdAt: "2026-12-07T16:30:00Z",
  };
}

describe("loadQuestionPage", () => {
  it("requests only the page holding the selected occurrence", async () => {
    const page = { messages: [message(150), message(153)], total: 200 };
    const fetchPage = vi.fn(async () => page);
    const signal = new AbortController().signal;

    const result = await loadQuestionPage(
      { messageId: 4, messageIndex: 153, preview: "Repeated question" },
      fetchPage,
      signal,
    );

    expect(fetchPage.mock.calls).toEqual([[4, signal]]);
    expect(result).toEqual({ page: 4, ...page });
  });

  it("does not substitute a different occurrence when the index no longer matches", async () => {
    const fetchPage = async () => ({ messages: [message(150)], total: 200 });
    const signal = new AbortController().signal;

    await expect(
      loadQuestionPage(
        { messageId: 4, messageIndex: 153, preview: "Repeated question" },
        fetchPage,
        signal,
      ),
    ).rejects.toThrow("Question is not in the requested page");
  });
});
