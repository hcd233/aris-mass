"use client";

import { useT } from "@/lib/i18n";
import { useAuth } from "@/lib/auth-context";
import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { ArrowLeft, History, Share2, Wrench } from "lucide-react";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import type { MessageItem } from "@/lib/types";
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
import { TruncatedText } from "@/components/truncated-text";
import { useIsMobile } from "@/hooks/use-mobile";
import { useInfiniteList } from "@/hooks/use-infinite-list";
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

// 阅读外壳（页头骨架 + 正文滚动区）首帧即按最终几何渲染：
// 元数据只填页头，消息第一页并行拉取只填正文，二者互不等待，加载过程不发生布局切换。
export default function SessionDetailClient({ sessionId }: { sessionId: number }) {
  const router = useRouter();
  const isMobile = useIsMobile();
  const t = useT();
  const { isDemo, isAdmin } = useAuth();
  const admin = isAdmin();
  const { loginEnabled, isInDemo, isPending, toggle } = useDemoWhitelist();
  const valid = Number.isSafeInteger(sessionId) && sessionId > 0;
  const [result, setResult] = useState<MetadataResult | null>(null);
  const [attempt, setAttempt] = useState(0);
  const metadata = result?.status === "ready" ? result.session : null;
  const metadataFailure = result && result.status !== "ready" ? result : null;
  const [toolsOpen, setToolsOpen] = useState(false);
  const [shareOpen, setShareOpen] = useState(false);
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [score, setScore] = useState<number | undefined>(undefined);
  const [scoring, setScoring] = useState(false);
  const [headerCompact, setHeaderCompact] = useState(false);
  const headerSentinelRef = useRef<HTMLDivElement | null>(null);
  const messagesScrollRootRef = useRef<HTMLDivElement | null>(null);
  const messagesSentinelRef = useRef<HTMLDivElement | null>(null);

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
  }, [isMobile]);
  /* eslint-enable react-hooks/set-state-in-effect */

  useEffect(() => {
    if (!valid) return;
    let active = true;
    void loadSessionMetadata(sessionId, admin).then((next) => {
      if (!active) return;
      setResult(next);
      if (next.status === "ready") setScore(next.session.score);
    });
    return () => {
      active = false;
    };
  }, [valid, sessionId, admin, attempt]);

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

  const toolsCount = metadata?.toolCount ?? 0;

  const messagesList = useInfiniteList<MessageItem>({
    fetcher: useCallback(
      async (offset, limit, signal) => {
        const page = Math.floor(offset / limit) + 1;
        const rsp = await api.listSessionMessages(sessionId, page, limit, signal);
        return {
          items: rsp.messages ?? [],
          total: Number(rsp.pageInfo?.total ?? 0),
        };
      },
      [sessionId],
    ),
    pageSize: 50,
    enabled: valid,
  });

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

  const { hasMore, loadMore, failed, reset: resetMessages } = messagesList;
  useEffect(() => {
    const root = messagesScrollRootRef.current;
    const sentinel = messagesSentinelRef.current;
    if (!sentinel || !hasMore || failed) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries[0]?.isIntersecting) {
          void loadMore();
        }
      },
      { root, rootMargin: "200px" },
    );
    io.observe(sentinel);
    return () => io.disconnect();
  }, [isMobile, hasMore, loadMore, failed]);

  const back = () => router.push("/sessions/");

  if (!valid) {
    return (
      <div className="flex flex-col items-center justify-center py-20">
        <p className="text-muted-foreground">{t("session_detail.invalid_id")}</p>
        <Button variant="outline" className="mt-4" onClick={back}>
          {t("session_detail.back_to_sessions")}
        </Button>
      </div>
    );
  }

  const messageCount = metadata?.messageCount ?? 0;
  const scoreDots = (
    <ScoreDots
      score={score}
      scoring={scoring}
      onScore={handleScore}
      onClear={handleDeleteScore}
      size={16}
    />
  );

  const headerContent = (
    <>
      <Button
        variant="ghost"
        size="icon-sm"
        onClick={back}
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
            {t("session_history.session_label").replace("{id}", String(sessionId))}
          </h1>
          {/* Agent 徽标跟标题同行：放在副标题下面会单独占一行，把头部塑成三层、
              还会把两行文字间的行距拉得像空隙。 */}
          {metadata ? (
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
          ) : (
            !metadataFailure && (
              <Skeleton aria-hidden className="placeholder-defer h-5 w-14 shrink-0 rounded-full" />
            )
          )}
        </div>
        {/* 副标题槽位常驻：占位与真实文本同高，元数据到达时页头不跳。 */}
        <div
          className={[
            "flex h-4 max-w-full min-w-0 items-center text-[11px] text-muted-foreground",
            "transition-[max-height,opacity] duration-200 ease-out overflow-hidden",
            isMobile && headerCompact ? "max-h-0 opacity-0" : "max-h-4 opacity-100",
          ]
            .filter(Boolean)
            .join(" ")}
        >
          {metadata ? (
            <TruncatedText side="bottom">
              {t("session_history.message_count")
                .replace("{count}", String(messageCount))
                .replace("{s}", messageCount === 1 ? "" : "s")}
              {metadata.apiKeyName ? ` · ${metadata.apiKeyName}` : ""}
            </TruncatedText>
          ) : (
            !metadataFailure && <Skeleton aria-hidden className="placeholder-defer h-2.5 w-28" />
          )}
        </div>
        {isMobile && metadata && !isDemo() && <div className="mt-1">{scoreDots}</div>}
      </div>

      {metadata ? (
        <>
          {!isDemo() && !isMobile && scoreDots}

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
                        metadata.shareID
                          ? "text-primary"
                          : "text-foreground/70 hover:text-foreground",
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
      ) : (
        // 操作区占位：宽度接近常见操作组合，元数据到达时标题不被挤动
        !metadataFailure && (
          <Skeleton aria-hidden className="placeholder-defer ml-auto h-8 w-28 md:ml-0 md:w-48" />
        )
      )}
    </>
  );

  const readingContent = metadataFailure ? (
    <SessionMetadataFailure
      result={metadataFailure}
      onRetry={() => {
        setResult(null);
        setAttempt((value) => value + 1);
        resetMessages();
      }}
      onBack={back}
    />
  ) : (
    <SessionImageProvider loadImage={loadSessionImage}>
      <SessionTranscript
        messages={messagesList.items}
        hasMore={hasMore}
        failed={failed}
        lastPageEmpty={messagesList.lastPageEmpty}
        loading={messagesList.loading}
        onLoadMore={loadMore}
        sentinelRef={messagesSentinelRef}
        emptyText={t("session_detail.no_messages")}
        endText={t("session_detail.end_of_conversation")}
      />
    </SessionImageProvider>
  );

  return (
    <>
      <ReadingLayout
        header={headerContent}
        toolsPanel={<ToolsRail fetchPage={fetchToolsPage} enabled={toolsOpen && toolsCount > 0} />}
        toolsOpen={toolsOpen}
        onToolsOpenChange={setToolsOpen}
        toolsCount={toolsCount}
        headerCompact={isMobile && headerCompact}
        headerSentinelRef={headerSentinelRef}
        messagesScrollRootRef={messagesScrollRootRef}
      >
        {readingContent}
      </ReadingLayout>

      {metadata && (
        <>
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
            description={t("session_detail.delete_dialog_desc").replace(
              "{id}",
              String(metadata.id),
            )}
            confirmLabel={t("common.delete")}
            loadingLabel={t("common.deleting")}
            loading={deleting}
            onConfirm={handleDelete}
          />
        </>
      )}
    </>
  );
}
