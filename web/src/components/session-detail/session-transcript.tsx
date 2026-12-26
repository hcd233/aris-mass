"use client";

import { useMemo, type ReactNode, type Ref } from "react";
import { MessagesSquare } from "lucide-react";
import type { AgentHarness, MessageItem } from "@/lib/types";
import { RequestTrace } from "@/components/request-trace";
import { useT } from "@/lib/i18n";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Marker, MarkerContent } from "@/components/ui/marker";
import { MessageScrollerItem } from "@/components/ui/message-scroller";
import { Skeleton } from "@/components/ui/skeleton";
import { ChainOfThought } from "@/components/chat/chain-of-thought";
import { ChatMessage, buildToolResultsByID } from "@/components/chat/chat-message";
import { groupTranscript } from "@/components/chat/transcript-groups";

interface SessionTranscriptProps {
  messages: MessageItem[];
  assistantHarness?: AgentHarness;
  hasMore: boolean;
  failed: boolean;
  traceId?: string;
  loading: boolean;
  lastPageEmpty: boolean;
  onLoadMore: () => void;
  /** 无限加载哨兵（IntersectionObserver 的 root 是 ReadingLayout 的 MessageScrollerViewport） */
  sentinelRef?: Ref<HTMLDivElement>;
  emptyText: string;
  endText: string;
  beforeMessages?: ReactNode;
  targetIndex?: number;
  showLoadMoreButton?: boolean;
}

/**
 * 会话转录（详情页与分享页共用）：渲染在 ReadingLayout 提供的 MessageScrollerContent 内，
 * 每个条目一个 MessageScrollerItem；连续工具步骤折叠为 Chain of Thought。
 */
export function SessionTranscript({
  messages,
  assistantHarness,
  hasMore,
  failed,
  traceId,
  loading,
  lastPageEmpty,
  onLoadMore,
  sentinelRef,
  emptyText,
  endText,
  beforeMessages,
  targetIndex,
  showLoadMoreButton,
}: SessionTranscriptProps) {
  const t = useT();
  const toolResultsByID = useMemo(() => buildToolResultsByID(messages), [messages]);
  const entries = useMemo(() => groupTranscript(messages), [messages]);

  if (messages.length === 0 && !failed && !beforeMessages) {
    if (!hasMore) {
      return (
        <div className="flex flex-col items-center justify-center py-20 text-center">
          <MessagesSquare className="mb-3 size-10 text-muted-foreground/40" />
          <p className="text-sm text-muted-foreground">{emptyText}</p>
        </div>
      );
    }
    if (!lastPageEmpty) {
      return (
        <div role="status" className="placeholder-defer space-y-5 py-3">
          <span className="sr-only">{t("common.loading")}</span>
          <Skeleton aria-hidden className="ml-auto h-16 w-2/3 rounded-[20px]" />
          <Skeleton aria-hidden className="h-24 w-3/4 rounded-xl" />
        </div>
      );
    }
  }

  return (
    <>
      {beforeMessages}
      {entries.map((entry, entryIndex) => {
        if (entry.kind === "steps") {
          const key = `steps-${entry.messages[0].messageIndex ?? entryIndex}`;
          return (
            <MessageScrollerItem key={key} messageId={key}>
              <ChainOfThought entry={entry} toolResultsByID={toolResultsByID} />
            </MessageScrollerItem>
          );
        }

        const { message, index } = entry;
        // 连接页使用本地稳定 ID，前插历史时保留原提问与滚动锚点。
        const messageIndex = assistantHarness ? message.id : message.messageIndex;
        const key = `message-${messageIndex ?? index}`;
        const isTarget = targetIndex !== undefined && messageIndex === targetIndex;
        return (
          <MessageScrollerItem
            key={key}
            messageId={key}
            data-message-index={messageIndex}
            data-question-target={isTarget || undefined}
            tabIndex={isTarget ? -1 : undefined}
            className="data-[question-target=true]:[content-visibility:visible] data-[question-target=true]:**:data-[slot=bubble-content]:ring-2 data-[question-target=true]:**:data-[slot=bubble-content]:ring-ring/60"
          >
            <ChatMessage
              message={message}
              toolResultsByID={toolResultsByID}
              assistantHarness={assistantHarness}
            />
          </MessageScrollerItem>
        );
      })}
      {failed ? (
        <Alert className="mx-auto flex w-fit flex-wrap items-center justify-center gap-3">
          <AlertTitle>{t("charts.failed_to_load")}</AlertTitle>
          <RequestTrace traceId={traceId} />
          <Button variant="outline" size="sm" onClick={onLoadMore}>
            {t("common.retry")}
          </Button>
        </Alert>
      ) : hasMore && (lastPageEmpty || showLoadMoreButton) ? (
        <div className="flex justify-center py-3">
          <Button variant="outline" size="sm" disabled={loading} onClick={onLoadMore}>
            {t(loading ? "common.loading" : "collapsible.show_more")}
          </Button>
        </div>
      ) : hasMore ? (
        <div ref={sentinelRef} className="flex justify-center py-3">
          <Skeleton className="h-4 w-32" />
        </div>
      ) : (
        <Marker variant="separator" className="pt-3 pb-1 text-xs">
          <MarkerContent>{endText}</MarkerContent>
        </Marker>
      )}
    </>
  );
}
