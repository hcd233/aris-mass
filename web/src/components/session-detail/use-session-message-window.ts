"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { parseError } from "@/lib/api-errors";
import type { MessageItem, SessionQuestionItem } from "@/lib/types";
import {
  isQuestionMessage,
  loadQuestionPage,
  SESSION_MESSAGE_PAGE_SIZE,
  type FetchSessionMessagePage,
} from "./session-question-page";

type MessageWindow = {
  firstPage: number;
  lastPage: number;
  messages: MessageItem[];
  total: number;
  lastPageEmpty: boolean;
};

type MessageRequest = { controller: AbortController; kind: "next" | "previous" | "jump" };

export function useSessionMessageWindow(
  fetchPage: FetchSessionMessagePage,
  enabled: boolean,
  onReadEarlierError: (err: unknown) => void,
  onJumpError: (err: unknown) => void,
) {
  const [messageWindow, setMessageWindow] = useState<MessageWindow | null>(null);
  const [loading, setLoading] = useState<"next" | "previous" | null>(null);
  const [failure, setFailure] = useState<{ traceId?: string } | null>(null);
  const [jumpTarget, setJumpTarget] = useState<SessionQuestionItem | null>(null);
  const [pendingQuestion, setPendingQuestion] = useState<number | null>(null);
  const inFlight = useRef<MessageRequest | null>(null);

  const loadAdjacent = useCallback(
    async (page: number, direction: "next" | "previous") => {
      if (inFlight.current) return;
      const request: MessageRequest = { controller: new AbortController(), kind: direction };
      const { signal } = request.controller;
      inFlight.current = request;
      setLoading(direction);
      if (direction === "next") setFailure(null);

      try {
        const result = await fetchPage(page, signal);
        if (signal.aborted) return;
        setMessageWindow((current) => ({
          firstPage: direction === "previous" ? page : (current?.firstPage ?? page),
          lastPage: direction === "next" ? page : (current?.lastPage ?? page),
          messages:
            direction === "previous"
              ? [...result.messages, ...(current?.messages ?? [])]
              : [...(current?.messages ?? []), ...result.messages],
          total: result.total,
          lastPageEmpty:
            direction === "next" ? result.messages.length === 0 : (current?.lastPageEmpty ?? false),
        }));
      } catch (err) {
        if (signal.aborted) return;
        if (direction === "next") setFailure({ traceId: parseError(err).traceId });
        else onReadEarlierError(err);
      } finally {
        if (inFlight.current === request) {
          inFlight.current = null;
          setLoading(null);
        }
      }
    },
    [fetchPage, onReadEarlierError],
  );

  useEffect(() => {
    if (!enabled) return;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- Start the first network request and expose its loading state.
    void loadAdjacent(1, "next");
    return () => {
      inFlight.current?.controller.abort();
      inFlight.current = null;
    };
  }, [enabled, loadAdjacent]);

  const jumpToQuestion = useCallback(
    async (question: SessionQuestionItem) => {
      const loaded = messageWindow?.messages.some((message) =>
        isQuestionMessage(message, question),
      );
      if (loaded) {
        if (inFlight.current?.kind === "jump") {
          inFlight.current.controller.abort();
          inFlight.current = null;
          setPendingQuestion(null);
        }
        setJumpTarget({ ...question });
        return;
      }

      inFlight.current?.controller.abort();
      const request: MessageRequest = { controller: new AbortController(), kind: "jump" };
      const { signal } = request.controller;
      inFlight.current = request;
      setLoading(null);
      setPendingQuestion(question.messageIndex);
      try {
        const { page, messages, total } = await loadQuestionPage(question, fetchPage, signal);
        if (signal.aborted) return;
        setMessageWindow({
          firstPage: page,
          lastPage: page,
          messages,
          total,
          lastPageEmpty: false,
        });
        setFailure(null);
        setJumpTarget({ ...question });
      } catch (err) {
        if (signal.aborted) return;
        if (!messageWindow) setFailure({ traceId: parseError(err).traceId });
        onJumpError(err);
      } finally {
        if (inFlight.current === request) {
          inFlight.current = null;
          setPendingQuestion(null);
        }
      }
    },
    [messageWindow, fetchPage, onJumpError],
  );

  const firstPage = messageWindow?.firstPage ?? 1;
  const lastPage = messageWindow?.lastPage ?? 0;
  const hasMore = messageWindow
    ? lastPage * SESSION_MESSAGE_PAGE_SIZE < messageWindow.total
    : enabled;
  const loadNext = useCallback(() => loadAdjacent(lastPage + 1, "next"), [lastPage, loadAdjacent]);
  const loadPrevious = () => loadAdjacent(firstPage - 1, "previous");
  const reset = useCallback(() => {
    inFlight.current?.controller.abort();
    inFlight.current = null;
    setLoading(null);
    setFailure(null);
    setJumpTarget(null);
    setPendingQuestion(null);
    setMessageWindow(null);
    void loadAdjacent(1, "next");
  }, [loadAdjacent]);

  return {
    messages: messageWindow?.messages ?? [],
    hasMore,
    hasPrevious: firstPage > 1,
    lastPageEmpty: messageWindow?.lastPageEmpty ?? false,
    failed: failure !== null,
    traceId: failure?.traceId,
    loadingNext: loading === "next",
    loadingPrevious: loading === "previous",
    loadNext,
    loadPrevious,
    reset,
    pendingQuestion,
    jumpTarget,
    jumpToQuestion,
  };
}
