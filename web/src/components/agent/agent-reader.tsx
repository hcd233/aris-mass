"use client";

import { useLayoutEffect, useMemo, useRef, useState, type ReactElement } from "react";
import { PAGE_TITLE_CLASS } from "@/components/page-header";
import { QuestionMenu, QuestionRail } from "@/components/session-detail/session-questions";
import { SessionTranscript } from "@/components/session-detail/session-transcript";
import { ReadingLayout } from "@/components/shared/reading-layout";
import { TruncatedText } from "@/components/truncated-text";
import { Button } from "@/components/ui/button";
import { TooltipProvider } from "@/components/ui/tooltip";
import { useIsMobile } from "@/hooks/use-mobile";
import { useT } from "@/lib/i18n";
import type { AgentSelection, SessionQuestionItem } from "@/lib/types";
import { cn } from "@/lib/utils";
import { buildTask } from "./actions";
import { canSubmit } from "./catalog";
import { AgentComposer } from "./composer";
import { ConnectEmpty } from "./connect-help";
import { useSessionTitle } from "./destination-bar";
import { LiveReading } from "./live-detail";
import { messagePrefix, toMessages } from "./messages";
import { targetKey } from "./selection";
import type { AgentSessionView } from "./use-agent-session";

function emptyLabel({ selection, status, catalogStatus, machines, transcript }: AgentSessionView) {
  if (status === "error" || catalogStatus === "error")
    return machines.length ? "session_detail.load_failed" : "agent.devices_error";
  if (status === "offline") return "agent.offline_empty";
  if (status === "readonly") return "agent.no_saved";
  if (transcript?.reason) return "agent.reason_" + transcript.reason;
  if (selection.sessionId) return "session_detail.no_messages";
  if (selection.workspaceId) return "agent.first_message";
  return selection.harness ? "agent.choose_session" : "agent.choose_device";
}

function useEndText({ status, transcript, reason, selection, catalog }: AgentSessionView) {
  const t = useT();
  if (status === "following") {
    const active = Array.from(transcript?.tools.values() ?? []).findLast(
      (tool) => tool.phase === "started",
    );
    return active ? t("agent.using_tool").replace("{name}", active.name) : t("agent.running");
  }
  const route = transcript?.route;
  if (route && selection.taskId === route.taskId) {
    const requested = catalog?.models?.find((model) => model.key === route.modelKey)?.name;
    return t(requested ? "agent.routed_model" : "agent.actual_model").replace(
      /\{(requested|actual)\}/g,
      (_, key) => (key === "requested" ? requested! : route.routedModel),
    );
  }
  if (status === "history") return t("common.loading");
  return t(status === "idle" && !reason ? "agent.latest" : "agent.saved");
}

type ReadingAnchor = { index: number; offset: number };

function firstVisible(root: HTMLElement): ReadingAnchor | null {
  const top = root.getBoundingClientRect().top;
  const items = root.querySelectorAll<HTMLElement>("[data-message-index]");
  // 长会话滚动时只测量二分定位所需的条目。
  let start = 0;
  let end = items.length;
  while (start < end) {
    const mid = Math.floor((start + end) / 2);
    if (items[mid].getBoundingClientRect().bottom <= top) start = mid + 1;
    else end = mid;
  }
  const item = items[start];
  return item
    ? { index: Number(item.dataset.messageIndex), offset: item.getBoundingClientRect().top - top }
    : null;
}

function restorePosition(root: HTMLElement, anchor: ReadingAnchor | null) {
  if (!anchor) {
    root.scrollTop = root.scrollHeight;
    return;
  }
  const node = root.querySelector<HTMLElement>(`[data-message-index="${anchor.index}"]`);
  if (!node) return;
  const rect = node.getBoundingClientRect();
  const offset = Math.max(anchor.offset, 1 - rect.height);
  const delta = rect.top - root.getBoundingClientRect().top - offset;
  // scrollTop 可能只支持整数，避免半像素偏差在多次排版时累积。
  if (Math.abs(delta) > 0.5) root.scrollTop += delta;
  return node;
}

function Conversation({ view }: { view: AgentSessionView }) {
  const { transcript, selection, status } = view;
  const t = useT();
  const title = useSessionTitle(view);
  const endText = useEndText(view);
  const mobile = useIsMobile();
  const rootRef = useRef<HTMLDivElement>(null);
  // null 表示跟随底部。用消息 ID 和相对偏移跨越移动布局重建，避免保留旧 DOM。
  const anchor = useRef<ReadingAnchor | null>(null);
  const scope = targetKey(selection);
  const [selected, setSelected] = useState<{ selection: AgentSelection; messageIndex: number }>();
  const jump = selected?.selection === selection ? selected : undefined;
  const { ids, history, user } = transcript ?? {};
  const prefix = useMemo(
    () => (ids && history ? messagePrefix({ ids, history, user: user ?? null }) : []),
    [ids, history, user],
  );
  const messages = useMemo(
    () => (transcript ? toMessages(transcript, prefix) : []),
    [transcript, prefix],
  );
  const questions = useMemo(
    () =>
      prefix.flatMap(({ id, message }) =>
        message.role === "user"
          ? [{ messageId: id, messageIndex: id, preview: String(message.content).slice(0, 120) }]
          : [],
      ),
    [prefix],
  );
  const questionControls = {
    questions,
    selectedIndex: jump?.messageIndex,
    pendingIndex: null,
    onSelect: ({ messageIndex }: SessionQuestionItem) => setSelected({ selection, messageIndex }),
  };

  // 保留页标题与选择栏，只有切换目标才重置阅读位置。
  useLayoutEffect(() => {
    anchor.current = null;
  }, [scope]);

  // 只跟随本页的消息区。正文换行、图片和输入框增高都可能改变可滚动距离。
  useLayoutEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    restorePosition(root, anchor.current);
    const onScroll = () => {
      const atEnd = root.scrollHeight - root.clientHeight - root.scrollTop <= 8;
      anchor.current = atEnd ? null : firstVisible(root);
    };
    // 消息区重建时屏外条目先按估高占位，浏览器完成排版后要按真实高度校准。
    const observer = new ResizeObserver(() => restorePosition(root, anchor.current));
    observer.observe(root);
    if (root.firstElementChild) observer.observe(root.firstElementChild);
    root.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      root.removeEventListener("scroll", onScroll);
      observer.disconnect();
    };
  }, [mobile]);

  useLayoutEffect(() => {
    const root = rootRef.current;
    if (root && messages.length && (!anchor.current || transcript?.prepend))
      restorePosition(root, anchor.current);
  }, [messages, transcript]);

  useLayoutEffect(() => {
    const root = rootRef.current;
    if (!jump || !root) return;
    anchor.current = { index: jump.messageIndex, offset: 24 };
    restorePosition(root, anchor.current)?.focus({ preventScroll: true });
  }, [jump]);

  const before = transcript?.before;
  const earlier = before && transcript.terminal && transcript.taskId !== selection.taskId;
  const canLoad = earlier && canSubmit(view, { ...selection, action: "history", before });
  function loadEarlier() {
    if (!canLoad) return;
    if (rootRef.current) anchor.current = firstVisible(rootRef.current);
    const input = buildTask(selection, { action: "history", before }, crypto.randomUUID());
    // 保留原窗口，失败与重连提示由输入区统一显示。
    void view.submit(input).catch(() => {});
  }

  const loading = !messages.length && view.busy;
  const header = (
    <div className="flex w-full min-w-0 items-center gap-3 md:gap-4">
      <h1 className={cn(PAGE_TITLE_CLASS, "shrink-0")}>{t("nav.agent_connections")}</h1>
      {title && (
        <>
          <span aria-hidden className="h-4 w-px shrink-0 bg-border md:h-5" />
          <TruncatedText
            render={<h2 />}
            className="min-w-0 flex-1 text-sm font-medium text-foreground/75 md:text-[15px]"
          >
            {title}
          </TruncatedText>
        </>
      )}
      {questions.length > 0 && <QuestionMenu {...questionControls} />}
    </div>
  );

  return (
    <div className="min-h-0 min-w-0 flex-1 [&_[data-slot=marker-content]]:max-w-[90%] [&_[data-slot=marker-content]]:wrap-anywhere [&>.page-surface]:h-full [&_header>div]:max-w-none [&_header>div]:px-4 [&_header>div]:pt-4 md:[&_header>div]:px-8 md:[&_header>div]:pt-8 lg:[&_header>div]:px-10 lg:[&_header>div]:pt-10 sm:[&_[data-slot=message-scroller-content]]:px-6">
      <ReadingLayout
        standalone
        header={header}
        headerCompact={false}
        toolsOpen={false}
        toolsCount={0}
        onToolsOpenChange={() => {}}
        toolsPanel={null}
        messagesScrollRootRef={rootRef}
        transcriptAside={
          questions.length ? (
            <QuestionRail {...questionControls} />
          ) : (
            <div aria-hidden className="hidden w-10 shrink-0 md:pointer-fine:block" />
          )
        }
      >
        {!view.machines.length && (status === "idle" || status === "offline") && !transcript ? (
          <ConnectEmpty />
        ) : (
          <SessionTranscript
            key={scope}
            messages={messages}
            assistantHarness={selection.harness ?? undefined}
            hasMore={loading}
            loading={loading}
            failed={false}
            lastPageEmpty={false}
            onLoadMore={loadEarlier}
            beforeMessages={
              earlier && (
                <div className="flex justify-center">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!canLoad}
                    onClick={loadEarlier}
                  >
                    {t("session_detail.load_previous")}
                  </Button>
                </div>
              )
            }
            targetIndex={jump?.messageIndex}
            emptyText={t(emptyLabel(view))}
            endText={endText}
          />
        )}
      </ReadingLayout>
    </div>
  );
}

export function AgentReader({ view }: { view: AgentSessionView }): ReactElement {
  return (
    <TooltipProvider>
      <div className="page-surface -mx-4 -my-4 flex h-[calc(100dvh-3.5rem)] min-w-0 flex-col overflow-hidden bg-background md:-mx-8 md:-my-8 md:h-dvh lg:-mx-10 lg:-my-10">
        <LiveReading value={view.holdLiveMessage}>
          <Conversation view={view} />
        </LiveReading>
        <footer className="w-full min-w-0 shrink-0 bg-background pt-2 pb-[max(1rem,env(safe-area-inset-bottom))] sm:pb-6 md:pointer-fine:pr-10">
          <div className="mx-auto w-full max-w-[768px] min-w-0 px-4 sm:px-6">
            <AgentComposer view={view} />
          </div>
        </footer>
      </div>
    </TooltipProvider>
  );
}
