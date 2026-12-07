"use client";

import { useT } from "@/lib/i18n";
import { useAuth } from "@/lib/auth-context";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { ArrowLeft, History, ListTree, Share2, Wrench } from "lucide-react";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import type { SessionQuestionItem } from "@/lib/types";
import { QuestionMenu, QuestionRail } from "./session-questions";
import { SESSION_MESSAGE_PAGE_SIZE, type FetchSessionMessagePage } from "./session-question-page";
import { useSessionMessageWindow } from "./use-session-message-window";
import { loadSessionMetadata, type MetadataResult } from "./session-metadata-load";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import {
  TooltipProvider,
  TooltipRoot,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip";
import { ShareDialog } from "@/components/share/share-dialog";
import { useIsMobile } from "@/hooks/use-mobile";
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { DeleteIconButton } from "@/components/delete-button";
import { DeleteConfirmDialog } from "@/components/delete-confirm-dialog";
import { SessionHistoryList } from "./session-history-list";
import { SessionTranscript } from "./session-transcript";
import { SessionImageProvider } from "@/components/chat/session-image-context";
import { ScoreDots } from "./score-dots";
import { ToolsRail, type FetchToolsPage } from "./tools-rail";
import { ReadingLayout } from "@/components/shared/reading-layout";
import { DemoAddButton } from "@/components/demo-add-button";
import { useDemoWhitelist } from "@/hooks/use-demo-whitelist";
import { toast } from "sonner";

export function SessionMetadataFailure({
  result,
  onRetry,
  onBack,
}: {
  result: Exclude<MetadataResult, { status: "ready" }>;
  onRetry: () => void;
  onBack: () => void;
}) {
  const t = useT();
  const messageKey =
    result.status === "failed"
      ? (result.messageKey ?? "session_detail.load_failed")
      : result.status === "not-found"
        ? "session_detail.session_not_found"
        : (result.messageKey ?? "session_detail.unavailable");
  return (
    <div className="flex flex-col items-center justify-center gap-4 px-4 py-20 text-center">
      <p role="alert" className="text-muted-foreground">
        {t(messageKey)}
      </p>
      <div className="flex flex-wrap justify-center gap-2">
        {result.status === "failed" && <Button onClick={onRetry}>{t("common.retry")}</Button>}
        <Button variant="outline" onClick={onBack}>
          {t("session_detail.back_to_sessions")}
        </Button>
      </div>
    </div>
  );
}

export default function SessionDetailClient({ sessionId }: { sessionId: number }) {
  const router = useRouter();
  const isMobile = useIsMobile();
  const t = useT();
  const { isDemo, isAdmin } = useAuth();
  const admin = isAdmin();
  const { loginEnabled, isInDemo, isPending, toggle } = useDemoWhitelist();
  const [result, setResult] = useState<MetadataResult | null>(null);
  const [attempt, setAttempt] = useState(0);
  const loadedMetadata = result?.status === "ready" ? result.session : null;
  const loading = result === null;
  const [toolsOpen, setToolsOpen] = useState(false);
  const [shareOpen, setShareOpen] = useState(false);
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [score, setScore] = useState<number | undefined>(undefined);
  const [scoring, setScoring] = useState(false);
  const [headerCompact, setHeaderCompact] = useState(false);
  const headerSentinelRef = useRef<HTMLDivElement | null>(null);
  const messagesScrollRootRef = useRef<HTMLDivElement | null>(null);
  const [questionList, setQuestionList] = useState<SessionQuestionItem[] | "failed" | null>(null);
  const [questionAttempt, setQuestionAttempt] = useState(0);

  /* eslint-disable react-hooks/set-state-in-effect -- IntersectionObserver callback inherently sets state on visibility changes */
  useEffect(() => {
    if (!isMobile) {
      setHeaderCompact(false);
      return;
    }
    const sentinel = headerSentinelRef.current;
    if (!sentinel) return;
    const io = new IntersectionObserver(([entry]) => setHeaderCompact(!entry.isIntersecting), {
      root: messagesScrollRootRef.current,
      threshold: 0,
      rootMargin: "0px",
    });
    io.observe(sentinel);
    return () => io.disconnect();
  }, [isMobile, loading, loadedMetadata]);
  /* eslint-enable react-hooks/set-state-in-effect */

  useEffect(() => {
    if (!sessionId || Number.isNaN(sessionId)) return;
    let active = true;
    void loadSessionMetadata(sessionId, admin).then((next) => {
      if (!active) return;
      setResult(next);
      if (next.status === "ready") setScore(next.session.score);
    });
    return () => {
      active = false;
    };
  }, [sessionId, admin, attempt]);

  const handleDelete = useCallback(async () => {
    setDeleting(true);
    try {
      await api.deleteSession(sessionId);
      toast.success(t("common.done"));
      router.push("/sessions/");
    } catch (err) {
      showErrorToast(err, { title: t("sessions.delete_error") });
    } finally {
      setDeleting(false);
      setDeleteConfirmOpen(false);
    }
  }, [sessionId, router, t]);

  const handleScore = useCallback(
    async (value: number) => {
      if (!sessionId || scoring) return;
      setScoring(true);
      try {
        await api.scoreSession({ sessionId, score: value });
        setScore(value);
        toast.success(t("sessions.scored"));
      } catch (err) {
        showErrorToast(err, { title: t("sessions.score_error") });
      } finally {
        setScoring(false);
      }
    },
    [sessionId, scoring, t],
  );

  const handleDeleteScore = useCallback(async () => {
    if (!sessionId || scoring) return;
    setScoring(true);
    try {
      await api.deleteScoreSession(sessionId);
      setScore(undefined);
      toast.success(t("sessions.score_removed"));
    } catch (err) {
      showErrorToast(err, { title: t("sessions.score_remove_error") });
    } finally {
      setScoring(false);
    }
  }, [sessionId, scoring, t]);

  const listEnabled = !!sessionId && !Number.isNaN(sessionId);
  const toolsListEnabled = listEnabled && (loadedMetadata?.toolCount ?? 0) > 0 && toolsOpen;

  const fetchMessagesPage = useCallback<FetchSessionMessagePage>(
    async (page, signal) => {
      const rsp = await api.listSessionMessages(sessionId, page, SESSION_MESSAGE_PAGE_SIZE, signal);
      return { messages: rsp.messages ?? [], total: Number(rsp.pageInfo?.total ?? 0) };
    },
    [sessionId],
  );

  const messagesList = useSessionMessageWindow(
    fetchMessagesPage,
    listEnabled,
    useCallback(() => toast.error(t("charts.failed_to_load")), [t]),
    useCallback(() => toast.error(t("session_detail.question_jump_failed")), [t]),
  );

  useEffect(() => {
    if (!listEnabled) return;
    const controller = new AbortController();
    const { signal } = controller;
    void api.listSessionQuestions(sessionId, signal).then(
      (rsp) => {
        if (!signal.aborted) setQuestionList(rsp.questions ?? []);
      },
      () => {
        if (!signal.aborted) setQuestionList("failed");
      },
    );
    return () => controller.abort();
  }, [listEnabled, questionAttempt, sessionId]);

  const fetchToolsPage = useCallback<FetchToolsPage>(
    async (page, pageSize, query, signal) => {
      const rsp = await api.listSessionTools(sessionId, page, pageSize, query, signal);
      return { items: rsp.tools ?? [], total: Number(rsp.pageInfo?.total ?? 0) };
    },
    [sessionId],
  );

  const loadSessionImage = useCallback(
    async (sha256: string) => (await api.getSessionImage(sessionId, sha256)).image,
    [sessionId],
  );

  const { hasMore, failed, loadNext, lastPageEmpty, jumpTarget, pendingQuestion } = messagesList;
  useLayoutEffect(() => {
    if (!jumpTarget) return;
    const root = messagesScrollRootRef.current;
    const target = root?.querySelector<HTMLElement>(
      `[data-message-index="${jumpTarget.messageIndex}"]`,
    );
    if (!root || !target) return;
    target.focus({ preventScroll: true });
    const offset = target.getBoundingClientRect().top - root.getBoundingClientRect().top;
    root.scrollTo({ top: root.scrollTop + offset - 24, behavior: "instant" });
  }, [jumpTarget, isMobile]);

  // Reset the scroll baseline in the same commit as a question jump.
  useLayoutEffect(() => {
    const root = messagesScrollRootRef.current;
    if (!root || !loadedMetadata || !hasMore || failed || lastPageEmpty || pendingQuestion !== null)
      return;
    let lastTop = root.scrollTop;
    const onScroll = () => {
      const top = root.scrollTop;
      if (top > lastTop && root.scrollHeight - top - root.clientHeight < 200) void loadNext();
      lastTop = top;
    };
    root.addEventListener("scroll", onScroll, { passive: true });
    return () => root.removeEventListener("scroll", onScroll);
  }, [
    isMobile,
    loadedMetadata,
    hasMore,
    loadNext,
    failed,
    lastPageEmpty,
    pendingQuestion,
    jumpTarget,
  ]);

  if (!sessionId || Number.isNaN(sessionId)) {
    return (
      <div className="flex flex-col items-center justify-center py-20">
        <p className="text-muted-foreground">{t("session_detail.invalid_id")}</p>
        <Button variant="outline" className="mt-4" onClick={() => router.push("/sessions/")}>
          {t("session_detail.back_to_sessions")}
        </Button>
      </div>
    );
  }

  if (loading) {
    return (
      <div className="mx-auto w-full max-w-[768px] space-y-5 py-6">
        <Skeleton className="h-8 w-48" />
        <div className="space-y-5">
          <Skeleton className="ml-auto h-20 w-3/4 rounded-[20px]" />
          <Skeleton className="h-32 w-full rounded-xl" />
          <Skeleton className="ml-auto h-16 w-2/3 rounded-[20px]" />
          <Skeleton className="h-24 w-full rounded-xl" />
        </div>
      </div>
    );
  }

  if (result.status !== "ready") {
    return (
      <SessionMetadataFailure
        result={result}
        onRetry={() => {
          setResult(null);
          setAttempt((value) => value + 1);
        }}
        onBack={() => router.push("/sessions/")}
      />
    );
  }

  const metadata = result.session;
  const messageCount = metadata.messageCount;

  const questionControls = {
    questions: Array.isArray(questionList) ? questionList : [],
    selectedIndex: jumpTarget?.messageIndex,
    pendingIndex: pendingQuestion,
    onSelect: messagesList.jumpToQuestion,
  };

  const headerContent = (
    <>
      <Button
        variant="ghost"
        size="icon-sm"
        onClick={() => router.push("/sessions/")}
        className="size-10 text-foreground/70 hover:text-foreground"
        aria-label={t("session_detail.back_aria")}
      >
        <ArrowLeft className="size-5" />
      </Button>

      {isMobile && (
        <Sheet>
          <SheetTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                className="size-10 text-foreground/70 hover:text-foreground"
                aria-label={t("session_detail.history_aria")}
              />
            }
          >
            <History className="size-5" />
          </SheetTrigger>
          <SheetContent
            side="bottom"
            showCloseButton={false}
            className="h-[80dvh] max-h-[80dvh] rounded-t-[20px] border-border/70 p-0"
          >
            <div className="flex h-full flex-col">
              <SheetHeader className="border-b border-border/60 px-4 py-3 text-left">
                <SheetTitle>{t("session_detail.history")}</SheetTitle>
              </SheetHeader>
              <div className="min-h-0 flex-1">
                <SessionHistoryList
                  activeSessionId={sessionId}
                  onSelect={(id) => router.push(`/sessions/detail?id=${id}`)}
                />
              </div>
            </div>
          </SheetContent>
        </Sheet>
      )}

      <div className="order-last flex w-full min-w-0 shrink-0 flex-col items-center px-1 leading-tight md:order-none md:w-auto md:flex-1 md:shrink">
        <div className="flex max-w-full min-w-0 items-center gap-1.5">
          <h1
            className={[
              "truncate font-display font-semibold tracking-tight text-foreground",
              "transition-[font-size] duration-200 ease-out",
              isMobile && headerCompact ? "text-[14px]" : "text-[15px]",
            ]
              .filter(Boolean)
              .join(" ")}
          >
            {t("session_history.session_label").replace("{id}", String(metadata.id))}
          </h1>
          {/* Agent 徽标跟标题同行：放在副标题下面会单独占一行，把头部塑成三层、
              还会把两行文字间的行距拉得像空隙。 */}
          <TooltipRoot>
            <TooltipTrigger
              render={
                <Badge
                  variant={
                    metadata.agentHarness && metadata.agentHarness !== "Other"
                      ? "secondary"
                      : "outline"
                  }
                  className="shrink-0 text-[11px]"
                >
                  {metadata.agentHarness || "Other"}
                </Badge>
              }
            />
            <TooltipContent side="bottom" className="max-w-xs break-all">
              {metadata.clientUA || t("sessions.ua_missing")}
            </TooltipContent>
          </TooltipRoot>
        </div>
        <p
          className={[
            "truncate text-[11px] text-muted-foreground",
            "transition-[max-height,opacity] duration-200 ease-out overflow-hidden",
            isMobile && headerCompact ? "max-h-0 opacity-0" : "max-h-4 opacity-100",
          ]
            .filter(Boolean)
            .join(" ")}
        >
          {t("session_history.message_count")
            .replace("{count}", String(messageCount))
            .replace("{s}", messageCount === 1 ? "" : "s")}
          {metadata.apiKeyName ? ` · ${metadata.apiKeyName}` : ""}
        </p>
        {isMobile && !isDemo() && (
          <div className="mt-1">
            <ScoreDots
              score={score}
              scoring={scoring}
              onScore={handleScore}
              onClear={handleDeleteScore}
              size={16}
            />
          </div>
        )}
      </div>

      {!isDemo() && !isMobile && (
        <ScoreDots
          score={score}
          scoring={scoring}
          onScore={handleScore}
          onClear={handleDeleteScore}
          size={16}
        />
      )}

      {!isDemo() && (
        <TooltipProvider>
          <TooltipRoot>
            <TooltipTrigger
              render={
                <Button
                  variant={metadata.shareID ? "secondary" : "ghost"}
                  size="icon-sm"
                  onClick={() => setShareOpen(true)}
                  className={[
                    "size-10",
                    metadata.shareID ? "text-primary" : "text-foreground/70 hover:text-foreground",
                  ].join(" ")}
                  aria-label={
                    metadata.shareID
                      ? t("session_detail.manage_share_aria")
                      : t("session_detail.share_aria")
                  }
                >
                  <Share2 className="size-5" />
                </Button>
              }
            />
            <TooltipContent side="top">
              {metadata.shareID
                ? t("session_detail.shared_title")
                : t("session_detail.share_title")}
            </TooltipContent>
          </TooltipRoot>
        </TooltipProvider>
      )}

      <DemoAddButton
        sessionId={metadata.id}
        inDemo={isInDemo(metadata.id)}
        pending={isPending(metadata.id)}
        loginEnabled={loginEnabled}
        onToggle={toggle}
        className="size-10"
        iconClassName="size-5"
      />

      <TooltipProvider>
        <TooltipRoot>
          <TooltipTrigger
            render={
              <DeleteIconButton
                locked={isDemo()}
                className="size-10 text-foreground/70"
                iconClassName="size-5"
                onClick={() => setDeleteConfirmOpen(true)}
                aria-label={t("session_detail.delete_aria")}
              />
            }
          />
          <TooltipContent side="top">
            {isDemo() ? t("common.demo_locked") : t("session_detail.delete_title")}
          </TooltipContent>
        </TooltipRoot>
      </TooltipProvider>

      {questionControls.questions.length > 0 && <QuestionMenu {...questionControls} />}

      {questionList === "failed" && (
        <TooltipRoot>
          <TooltipTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="icon-lg"
                aria-label={t("session_detail.questions_retry")}
                onClick={() => {
                  setQuestionList(null);
                  setQuestionAttempt((value) => value + 1);
                }}
              />
            }
          >
            <ListTree aria-hidden />
          </TooltipTrigger>
          <TooltipContent>{t("session_detail.questions_retry")}</TooltipContent>
        </TooltipRoot>
      )}

      {metadata.toolCount > 0 && (
        <TooltipProvider>
          <TooltipRoot>
            <TooltipTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() => setToolsOpen((v) => !v)}
                  className={[
                    "relative size-10",
                    toolsOpen
                      ? "bg-secondary text-foreground"
                      : "text-foreground/70 hover:text-foreground",
                  ].join(" ")}
                  aria-label={t("session_detail.toggle_tools_aria")}
                >
                  <Wrench className="size-5" />
                  <Badge
                    className="absolute -top-1 -right-1 h-4 min-w-4 px-1 text-[11px] tabular-nums"
                    aria-hidden
                  >
                    {metadata.toolCount}
                  </Badge>
                </Button>
              }
            />
            <TooltipContent side="top">{t("session_detail.tools_title")}</TooltipContent>
          </TooltipRoot>
        </TooltipProvider>
      )}
    </>
  );

  const readingContent = (
    <SessionImageProvider loadImage={loadSessionImage}>
      <SessionTranscript
        messages={messagesList.messages}
        hasMore={hasMore}
        failed={failed}
        lastPageEmpty={lastPageEmpty}
        loading={messagesList.loadingNext || pendingQuestion !== null}
        onLoadMore={loadNext}
        showLoadMoreButton
        targetIndex={jumpTarget?.messageIndex}
        beforeMessages={
          messagesList.hasPrevious && (
            <div className="flex justify-center">
              <Button
                variant="outline"
                size="sm"
                disabled={messagesList.loadingPrevious || pendingQuestion !== null}
                onClick={messagesList.loadPrevious}
              >
                {t(
                  messagesList.loadingPrevious ? "common.loading" : "session_detail.load_previous",
                )}
              </Button>
            </div>
          )
        }
        emptyText={t("session_detail.no_messages")}
        endText={t("session_detail.end_of_conversation")}
      />
    </SessionImageProvider>
  );

  const toolsPanelContent = <ToolsRail fetchPage={fetchToolsPage} enabled={toolsListEnabled} />;

  return (
    <>
      <ReadingLayout
        header={headerContent}
        toolsPanel={toolsPanelContent}
        toolsOpen={toolsOpen}
        onToolsOpenChange={setToolsOpen}
        toolsCount={metadata.toolCount}
        headerCompact={isMobile && headerCompact}
        headerSentinelRef={headerSentinelRef}
        messagesScrollRootRef={messagesScrollRootRef}
        transcriptAside={
          questionControls.questions.length > 0 ? <QuestionRail {...questionControls} /> : null
        }
      >
        {readingContent}
      </ReadingLayout>

      <ShareDialog
        sessionId={metadata.id}
        existingShareID={metadata.shareID}
        open={shareOpen}
        onOpenChange={setShareOpen}
      />

      <DeleteConfirmDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title={t("session_detail.delete_dialog_title")}
        description={t("session_detail.delete_dialog_desc").replace("{id}", String(metadata.id))}
        confirmLabel={t("common.delete")}
        loadingLabel={t("common.deleting")}
        loading={deleting}
        onConfirm={handleDelete}
      />
    </>
  );
}
