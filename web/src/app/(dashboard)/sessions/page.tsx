"use client";

import { useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { usePersistentState } from "@/hooks/use-persistent-state";
import { usePaginatedList } from "@/hooks/use-paginated-list";
import { api } from "@/lib/api-client";
import { showErrorToast } from "@/lib/api-error-handler";
import type { SessionSummary } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { SessionActionButton } from "@/components/session-action-button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { TooltipRoot, TooltipTrigger, TooltipContent } from "@/components/ui/tooltip";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Item,
  ItemActions,
  ItemContent,
  ItemFooter,
  ItemGroup,
  ItemMedia,
} from "@/components/ui/item";
import { AlertCircle, MessageSquare, Trash2, Lock, Share2 } from "lucide-react";
import { SortableHead } from "@/components/shared/sortable-head";
import { ShareDialog } from "@/components/share/share-dialog";
import { useI18n } from "@/lib/i18n";
import { useAuth } from "@/lib/auth-context";
import { PermissionGuard } from "@/components/permission-guard";
import { useIsMobile } from "@/hooks/use-mobile";
import { cn, formatDateTime, truncateText } from "@/lib/utils";
import { ScoreDots } from "@/components/session-detail/score-dots";
import { PageHeader } from "@/components/page-header";
import { ListEmptyState } from "@/components/list-empty-state";
import { TableSkeleton } from "@/components/table-skeleton";
import { PaginationBar } from "@/components/pagination-bar";
import { TimeRangePicker } from "@/components/ui/time-range-picker";
import type { TimeRangeKey } from "@/lib/time-range";
import { computeRange } from "@/lib/time-range";
import { DeleteIconButton } from "@/components/delete-button";
import { DeleteConfirmDialog } from "@/components/delete-confirm-dialog";
import { useDeleteConfirm } from "@/hooks/use-delete-confirm";
import { toast } from "sonner";
import { ProviderIcon } from "@/components/provider-icon";
import { DemoAddButton } from "@/components/demo-add-button";
import { useDemoWhitelist } from "@/hooks/use-demo-whitelist";
import { FilterBar } from "@/components/filter-bar/filter-bar";
import { useFilterBar } from "@/components/filter-bar/use-filter-bar";
import type { FacetDef, FilterBarQueryParams } from "@/components/filter-bar/types";
import { TruncatedText } from "@/components/truncated-text";

type SortDir = "asc" | "desc";

/* Table-Fit 列宽预算（1280 视口容器实测 902px，1512 视口 1134px，1728 视口 1350px）：
 * 窄表先把 ID、模型移到摘要下方；不足 34rem 时日期和时间分两行。
 * 「摘要」是唯一不声明宽度的主列，吃剩余空间；次要列按容器宽度逐级展开：
 * 消息 53rem → 工具 58rem → 评分 66rem → Agent 73rem。Agent 是标签列，
 * 空间不足时最先收起，评分 / 消息数 / 工具数优先。阈值是表格可用宽度，不是视口宽度。 */
const SHOW_ID_FROM = "hidden @min-[34rem]:table-cell";
const SHOW_MODELS_FROM = "hidden @min-[44rem]:table-cell";
const SHOW_MESSAGE_FROM = "hidden @min-[53rem]:table-cell";
const SHOW_TOOL_FROM = "hidden @min-[58rem]:table-cell";
const SHOW_SCORE_FROM = "hidden @min-[66rem]:table-cell";
const SHOW_AGENT_FROM = "hidden @min-[73rem]:table-cell";

const SORTABLE_COLUMNS: Record<string, string> = {
  createdAt: "created_at",
  messageCount: "message_count",
  toolCount: "tool_count",
};

export default function SessionsPage() {
  const { t, locale } = useI18n();
  const router = useRouter();
  const isMobile = useIsMobile();
  const { isDemo } = useAuth();
  const { loginEnabled, isInDemo, isPending, toggle } = useDemoWhitelist();
  const [timeRange, setTimeRange] = usePersistentState<TimeRangeKey>(
    "dashboard.sessions.timeRange",
    "30d",
  );
  const [customStart, setCustomStart] = usePersistentState("dashboard.sessions.customStart", "");
  const [customEnd, setCustomEnd] = usePersistentState("dashboard.sessions.customEnd", "");
  const [sort, setSort] = useState<{ field: string; dir: SortDir }>({
    field: "created_at",
    dir: "desc",
  });
  const [scoring, setScoring] = useState<number | null>(null);
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [batchDeleting, setBatchDeleting] = useState(false);
  const [batchDeleteConfirmOpen, setBatchDeleteConfirmOpen] = useState(false);
  const [shareSession, setShareSession] = useState<{
    sessionId: number;
    existingShareID?: string;
  } | null>(null);

  const openShare = (s: SessionSummary) => {
    setShareSession({ sessionId: s.id, existingShareID: s.shareID });
  };

  const handleShareCreated = (shareID: string) => {
    if (!shareSession) return;
    const sessionId = shareSession.sessionId;
    setSessions((prev) => prev.map((s) => (s.id === sessionId ? { ...s, shareID } : s)));
  };

  const fetchOptionsFor = useCallback(
    (field: "score" | "model" | "messageCount" | "harness") => async () => {
      const { startTime, endTime } = computeRange(timeRange, customStart, customEnd);
      const rsp = await api.listSessionOptions({ field, startTime, endTime });
      return rsp.items ?? [];
    },
    [timeRange, customStart, customEnd],
  );

  const facets = useMemo<FacetDef[]>(
    () => [
      {
        key: "score",
        label: t("sessions.filter_score"),
        options: fetchOptionsFor("score"),
        formatValue: (v) => (v === "unscored" ? t("sessions.filter_unscored") : `★${v}`),
      },
      { key: "model", label: t("sessions.filter_model"), options: fetchOptionsFor("model") },
      {
        key: "harness",
        label: t("sessions.filter_harness"),
        options: fetchOptionsFor("harness"),
        single: true,
      },
      {
        key: "messageCount",
        label: t("sessions.filter_message_count"),
        options: fetchOptionsFor("messageCount"),
      },
    ],
    // locale 必须在依赖里：t 引用已稳定（见 lib/i18n.tsx），翻译文本刷新只能靠 locale 驱动重算
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [locale, fetchOptionsFor],
  );

  const filterBar = useFilterBar({
    persistKey: "dashboard.sessions",
    facets,
    freeTextPlaceholder: t("sessions.search_placeholder"),
    legacyKeys: {
      score: "dashboard.sessions.filterScore",
      model: "dashboard.sessions.filterModel",
      messageCount: "dashboard.sessions.filterMessageCount",
      _draft: "dashboard.sessions.searchInput",
    },
    legacyFreeTextKey: "dashboard.sessions.keyword",
    optionsCacheKey: `${timeRange}:${customStart}:${customEnd}`,
  });
  const { queryParams } = filterBar;

  interface SessionsQuery {
    page: number;
    pageSize: number;
    range: TimeRangeKey;
    cs: string;
    ce: string;
    sortState: { field: string; dir: SortDir };
    qp: FilterBarQueryParams;
    silent?: boolean;
  }

  const queryScope = useRef(0);
  const lastRequest = useRef<SessionsQuery | null>(null);
  const {
    items: sessions,
    setItems: setSessions,
    pageInfo,
    loading,
    failed,
    load,
  } = usePaginatedList({
    persistKey: "dashboard.sessions",
    errorTitle: t("sessions.load_error"),
    fetchPage: async (
      page,
      pageSize,
      q: Omit<SessionsQuery, "page" | "pageSize" | "silent">,
      signal: AbortSignal,
    ) => {
      const { startTime, endTime } = computeRange(q.range, q.cs, q.ce);
      const rsp = await api.listSessions(
        {
          page,
          pageSize,
          sort: q.sortState.dir,
          sortField: q.sortState.field,
          startTime,
          endTime,
          keyword: q.qp.freeText || undefined,
          filter: q.qp.filter,
        },
        signal,
      );
      return { items: rsp.sessions, pageInfo: rsp.pageInfo };
    },
  });
  const fetchSessions = async (request: SessionsQuery) => {
    const { page, pageSize, silent, ...q } = request;
    lastRequest.current = request;
    if (!silent) {
      // 新条件不能沿用旧行（即使新请求失败），也不能继续确认对这些行的删除。
      setSessions([]);
      setSelected(new Set());
      setBatchDeleteConfirmOpen(false);
    }
    const result = await load(page, pageSize, q, { silent });
    if (!result || lastRequest.current !== request) return;
    if (result.pageInfo) {
      lastRequest.current = {
        ...request,
        page: result.pageInfo.page,
        pageSize: result.pageInfo.pageSize,
      };
    }
    if (silent) {
      const visible = new Set(result.items?.map((s) => s.id));
      setSelected((prev) => new Set([...prev].filter((id) => visible.has(id))));
    }
  };

  const startQuery = (request: SessionsQuery) => {
    queryScope.current++;
    return fetchSessions(request);
  };

  const refreshAfterDelete = (scope: number) => {
    const request = lastRequest.current;
    if (request && queryScope.current === scope) {
      void fetchSessions({ ...request, silent: true });
    }
  };

  const currentQuery = (): Omit<SessionsQuery, "page" | "pageSize"> => ({
    range: timeRange,
    cs: customStart,
    ce: customEnd,
    sortState: sort,
    qp: queryParams,
  });

  /* eslint-disable react-hooks/set-state-in-effect, react-hooks/exhaustive-deps -- token 变化回到第 1 页查询；挂载时以持久化筛选发起首次查询 */
  useLayoutEffect(() => {
    startQuery({ page: 1, pageSize: pageInfo.pageSize, ...currentQuery() });
  }, [queryParams]);
  /* eslint-enable react-hooks/set-state-in-effect, react-hooks/exhaustive-deps */

  const refresh = (page: number, pageSize?: number) => {
    return startQuery({ page, pageSize: pageSize ?? pageInfo.pageSize, ...currentQuery() });
  };

  const handleSort = (field: string) => {
    const newSort: { field: string; dir: SortDir } =
      sort.field === field
        ? { field, dir: sort.dir === "asc" ? "desc" : "asc" }
        : { field, dir: "desc" };
    setSort(newSort);
    startQuery({ page: 1, pageSize: pageInfo.pageSize, ...currentQuery(), sortState: newSort });
  };

  const sortProps = { sortField: sort.field, sort: sort.dir, onSort: handleSort };

  const deleteConfirm = useDeleteConfirm<SessionSummary>({
    onConfirm: async (s) => {
      const scope = queryScope.current;
      await api.deleteSession(s.id);
      toast.success(t("sessions.delete_success"));
      refreshAfterDelete(scope);
    },
    onError: (err) => showErrorToast(err, { title: t("sessions.delete_error") }),
  });

  // 已离开当前页的行不能再被确认删除；关闭旧确认，避免下次选择其他行时自动重开。
  if (deleteConfirm.target && !sessions.some((s) => s.id === deleteConfirm.target?.id)) {
    deleteConfirm.close();
  }
  if (batchDeleteConfirmOpen && !selected.size) setBatchDeleteConfirmOpen(false);

  const toggleSelect = (id: number) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  const toggleSelectAll = () => {
    if (selected.size === sessions.length) {
      setSelected(new Set());
    } else {
      setSelected(new Set(sessions.map((s) => s.id)));
    }
  };

  const handleBatchDelete = async () => {
    if (!batchDeleteConfirmOpen || !selected.size || batchDeleting) return;
    const scope = queryScope.current;
    setBatchDeleting(true);
    try {
      const ids = Array.from(selected);
      const rsp = await api.batchDeleteSessions(ids);
      const failed = rsp.failures?.length ?? 0;
      if (failed > 0) {
        toast.warning(
          t("sessions.batch_delete_warning")
            .replace("{deleted}", String(rsp.deletedCount))
            .replace("{failed}", String(failed)),
        );
      } else {
        toast.success(
          t("sessions.batch_delete_success").replace("{count}", String(rsp.deletedCount)),
        );
      }
      if (queryScope.current === scope) setSelected(new Set());
      refreshAfterDelete(scope);
    } catch (err) {
      showErrorToast(err, { title: t("sessions.batch_delete_error") });
    } finally {
      setBatchDeleting(false);
      setBatchDeleteConfirmOpen(false);
    }
  };

  const handleScoreSession = async (sessionId: number, score: number) => {
    if (scoring !== null) return;
    setScoring(sessionId);
    try {
      await api.scoreSession({ sessionId, score });
      setSessions((prev) => prev.map((s) => (s.id === sessionId ? { ...s, score } : s)));
      toast.success(t("sessions.scored"));
    } catch (err) {
      showErrorToast(err, { title: t("sessions.score_error") });
    } finally {
      setScoring(null);
    }
  };

  const handleDeleteScore = async (sessionId: number) => {
    if (scoring !== null) return;
    setScoring(sessionId);
    try {
      await api.deleteScoreSession(sessionId);
      setSessions((prev) => prev.map((s) => (s.id === sessionId ? { ...s, score: undefined } : s)));
      toast.success(t("sessions.score_removed"));
    } catch (err) {
      showErrorToast(err, { title: t("sessions.score_remove_error") });
    } finally {
      setScoring(null);
    }
  };

  return (
    <PermissionGuard module="sessions">
      <div className="flex flex-col gap-5 md:gap-6">
        <PageHeader title={t("sessions.title")} description={t("sessions.subtitle")} />

        <Card className="gap-3 pt-4">
          <CardHeader className="flex min-h-8 flex-row flex-wrap items-center justify-between gap-2">
            <CardTitle className="font-display max-sm:text-sm">
              {t("sessions.all_sessions")}
            </CardTitle>
            {selected.size > 0 && (
              <Button
                variant="destructive"
                size="sm"
                className="max-sm:gap-1 max-sm:px-2"
                disabled={isDemo()}
                onClick={() => setBatchDeleteConfirmOpen(true)}
              >
                {isDemo() ? <Lock data-icon="inline-start" /> : <Trash2 data-icon="inline-start" />}
                {t("common.delete")} {selected.size}
              </Button>
            )}
          </CardHeader>
          <CardContent className="@container">
            {/* Filters — faceted bar */}
            <div className="@container/filters mb-4 flex flex-wrap items-center gap-3">
              <TimeRangePicker
                value={timeRange}
                customStart={customStart}
                customEnd={customEnd}
                onChange={(key, cs, ce) => {
                  setTimeRange(key);
                  setCustomStart(cs);
                  setCustomEnd(ce);
                  startQuery({
                    page: 1,
                    pageSize: pageInfo.pageSize,
                    range: key,
                    cs,
                    ce,
                    sortState: sort,
                    qp: queryParams,
                  });
                }}
              />
              <FilterBar
                {...filterBar}
                facets={facets}
                placeholder={t("sessions.search_placeholder")}
              />
            </div>
            {filterBar.tokens.length > 0 && (
              <p className="-mt-2 mb-3 text-xs text-muted-foreground">
                {t("filter_bar.applied_count").replace("{count}", String(filterBar.tokens.length))}
              </p>
            )}

            {failed && (
              <div
                role="alert"
                className="mb-4 flex flex-wrap items-center gap-2 rounded-md border p-3 text-sm"
              >
                <AlertCircle aria-hidden="true" className="size-4 text-destructive" />
                <span>{t("charts.failed_to_load")}</span>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    if (lastRequest.current) void fetchSessions(lastRequest.current);
                  }}
                >
                  {t("common.retry")}
                </Button>
              </div>
            )}
            {loading ? (
              <TableSkeleton rows={5} rowClassName="h-10" />
            ) : failed && sessions.length === 0 ? null : sessions.length === 0 ? (
              filterBar.tokens.length > 0 ? (
                <ListEmptyState
                  icon={MessageSquare}
                  message={t("sessions.no_match")}
                  action={
                    <Button variant="outline" size="sm" onClick={filterBar.clearTokens}>
                      {t("filter_bar.clear_filters")}
                    </Button>
                  }
                />
              ) : (
                <ListEmptyState
                  icon={MessageSquare}
                  message={t("sessions.no_sessions")}
                  hint={t("sessions.empty_hint")}
                  action={
                    <Button
                      variant="outline"
                      size="sm"
                      nativeButton={false}
                      render={<Link href="/apikeys/" />}
                    >
                      {t("sessions.empty_action")}
                    </Button>
                  }
                />
              )
            ) : (
              <>
                {isMobile ? (
                  <ItemGroup className="gap-3">
                    {sessions.map((s) => {
                      const isSelected = selected.has(s.id);
                      return (
                        <Item
                          key={s.id}
                          variant="outline"
                          role="listitem"
                          data-state={isSelected ? "selected" : undefined}
                          className="cursor-pointer gap-y-2.5 hover:bg-muted/50 has-[:focus-visible]:border-primary-ink data-[state=selected]:border-primary-ink/60 data-[state=selected]:bg-accent/50"
                          onClick={() => {
                            router.push(`/sessions/detail/?id=${s.id}`);
                          }}
                        >
                          <ItemMedia>
                            <Checkbox
                              checked={isSelected}
                              onCheckedChange={() => toggleSelect(s.id)}
                              onClick={(e) => e.stopPropagation()}
                              aria-label={t("sessions.select_aria").replace("{id}", String(s.id))}
                            />
                          </ItemMedia>
                          <ItemContent className="min-w-0">
                            <TruncatedText
                              render={
                                <Link
                                  href={`/sessions/detail/?id=${s.id}`}
                                  onClick={(e) => e.stopPropagation()}
                                />
                              }
                              className="block w-full rounded-sm text-sm leading-snug font-medium hover:underline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
                            >
                              {s.summary ||
                                t("sessions.untitled_session").replace("{id}", String(s.id))}
                            </TruncatedText>
                          </ItemContent>
                          <ItemFooter className="min-w-0 flex-wrap justify-start gap-x-3 gap-y-1 text-xs text-muted-foreground tabular-nums">
                            <span>
                              {t("common.id")}: {s.id}
                            </span>
                            <time dateTime={s.createdAt}>{formatDateTime(s.createdAt)}</time>
                            <div className="flex w-full flex-wrap items-center gap-x-3 gap-y-1">
                              <span>
                                {t("sessions.msg_count").replace(
                                  "{count}",
                                  String(s.messageCount ?? 0),
                                )}
                              </span>
                              <span>
                                {t("sessions.tool_count").replace(
                                  "{count}",
                                  String(s.toolCount ?? 0),
                                )}
                              </span>
                              <Badge variant="secondary" className="max-w-full px-2">
                                {s.agentHarness ? (
                                  <TruncatedText>{s.agentHarness}</TruncatedText>
                                ) : (
                                  "Other"
                                )}
                              </Badge>
                              {s.modelIds && s.modelIds.length > 0 && (
                                <div className="flex flex-wrap items-center gap-1.5">
                                  {s.modelIds.map((m) => (
                                    <ProviderIcon key={m} protocol={m} size={14} />
                                  ))}
                                </div>
                              )}
                            </div>
                          </ItemFooter>
                          <ItemActions className="min-w-0 basis-full flex-wrap justify-end gap-1 border-t border-border/70 pt-1.5">
                            {!isDemo() && (
                              <div className="mr-auto">
                                <ScoreDots
                                  score={s.score}
                                  scoring={scoring === s.id}
                                  onScore={(v) => handleScoreSession(s.id, v)}
                                  onClear={() => handleDeleteScore(s.id)}
                                  size={12}
                                />
                              </div>
                            )}
                            <DemoAddButton
                              sessionId={s.id}
                              inDemo={isInDemo(s.id)}
                              pending={isPending(s.id)}
                              loginEnabled={loginEnabled}
                              onToggle={toggle}
                            />
                            {!isDemo() && (
                              <SessionActionButton
                                icon={Share2}
                                active={!!s.shareID}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  openShare(s);
                                }}
                                aria-label={
                                  s.shareID
                                    ? t("session_detail.manage_share_aria")
                                    : t("session_detail.share_aria")
                                }
                              />
                            )}
                            <DeleteIconButton
                              locked={isDemo()}
                              disabled={deleteConfirm.loading && deleteConfirm.target?.id === s.id}
                              onClick={(e) => {
                                e.stopPropagation();
                                deleteConfirm.openDelete(s);
                              }}
                              aria-label={t("sessions.delete_aria")}
                            />
                          </ItemActions>
                        </Item>
                      );
                    })}
                  </ItemGroup>
                ) : (
                  <Table fit>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-8 [&_[role=checkbox]]:after:-inset-x-2">
                          <Checkbox
                            checked={sessions.length > 0 && selected.size === sessions.length}
                            indeterminate={selected.size > 0 && selected.size < sessions.length}
                            onCheckedChange={toggleSelectAll}
                            aria-label={t("sessions.select_all_aria")}
                          />
                        </TableHead>
                        <TableHead className={cn("w-[4rem]", SHOW_ID_FROM)}>
                          {t("common.id")}
                        </TableHead>
                        <SortableHead
                          {...sortProps}
                          className="w-[11rem] @max-[34rem]:w-[5.75rem]"
                          label={t("sessions.time")}
                          field={SORTABLE_COLUMNS.createdAt}
                        />
                        {/* 摘要不声明宽度：fixed 布局把剩余空间全给这一列 */}
                        <TableHead>{t("sessions.summary")}</TableHead>
                        <TableHead className={cn("w-[120px] text-center", SHOW_SCORE_FROM)}>
                          {t("sessions.score")}
                        </TableHead>
                        <SortableHead
                          {...sortProps}
                          className={cn("w-[7.3rem]", SHOW_MESSAGE_FROM)}
                          label={t("sessions.messages")}
                          field={SORTABLE_COLUMNS.messageCount}
                        />
                        <SortableHead
                          {...sortProps}
                          className={cn("w-[5.5rem]", SHOW_TOOL_FROM)}
                          label={t("sessions.tools")}
                          field={SORTABLE_COLUMNS.toolCount}
                        />
                        <TableHead className={cn("w-[120px]", SHOW_AGENT_FROM)}>
                          {t("sessions.harness")}
                        </TableHead>
                        <TableHead className={cn("w-[140px]", SHOW_MODELS_FROM)}>
                          {t("sessions.models")}
                        </TableHead>
                        <TableHead className="w-[140px]">
                          {/* sr-only 只能包文字：直接写在 th 上会把它变成绝对定位，
                              该列宽度因此不计入 fixed 布局的声明总和，剩下一截空白既不归
                              主列也不归任何列（实测 902px 容器丢 53px） */}
                          <span className="sr-only">{t("common.actions")}</span>
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {sessions.map((s) => {
                        const isSelected = selected.has(s.id);
                        return (
                          <TableRow
                            key={s.id}
                            data-state={isSelected ? "selected" : undefined}
                            className="cursor-pointer"
                            onClick={() => {
                              router.push(`/sessions/detail/?id=${s.id}`);
                            }}
                          >
                            <TableCell className="[&_[role=checkbox]]:after:-inset-x-2">
                              <Checkbox
                                checked={isSelected}
                                onCheckedChange={() => toggleSelect(s.id)}
                                onClick={(e) => e.stopPropagation()}
                                aria-label={t("sessions.select_aria").replace("{id}", String(s.id))}
                              />
                            </TableCell>
                            <TableCell
                              className={cn("text-xs text-muted-foreground", SHOW_ID_FROM)}
                            >
                              {s.id}
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground tabular-nums @max-[34rem]:whitespace-normal">
                              {formatDateTime(s.createdAt)}
                            </TableCell>
                            <TableCell>
                              <TruncatedText
                                render={
                                  <Link
                                    href={`/sessions/detail/?id=${s.id}`}
                                    onClick={(e) => e.stopPropagation()}
                                  />
                                }
                                className="block rounded-sm text-left hover:underline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
                              >
                                {s.summary ||
                                  t("sessions.untitled_session").replace("{id}", String(s.id))}
                              </TruncatedText>
                              <div className="flex items-center gap-1.5 text-xs text-muted-foreground @min-[44rem]:hidden">
                                <span className="@min-[34rem]:hidden">
                                  {t("common.id")}: {s.id}
                                </span>
                                {s.modelIds?.length ? (
                                  <TruncatedText>{s.modelIds.join(", ")}</TruncatedText>
                                ) : null}
                              </div>
                            </TableCell>
                            <TableCell className={cn("w-[120px]", SHOW_SCORE_FROM)}>
                              <div className="flex justify-center">
                                <ScoreDots
                                  score={s.score}
                                  scoring={scoring === s.id}
                                  onScore={(v) => handleScoreSession(s.id, v)}
                                  onClear={() => handleDeleteScore(s.id)}
                                  size={12}
                                />
                              </div>
                            </TableCell>
                            <TableCell className={cn("tabular-nums", SHOW_MESSAGE_FROM)}>
                              {s.messageCount ?? 0}
                            </TableCell>
                            <TableCell className={cn("tabular-nums", SHOW_TOOL_FROM)}>
                              {s.toolCount ?? 0}
                            </TableCell>
                            <TableCell className={SHOW_AGENT_FROM}>
                              <Badge
                                variant={
                                  s.agentHarness && s.agentHarness !== "Other"
                                    ? "secondary"
                                    : "outline"
                                }
                                className="max-w-full px-2 text-xs"
                              >
                                {s.agentHarness ? (
                                  <TruncatedText>{s.agentHarness}</TruncatedText>
                                ) : (
                                  "Other"
                                )}
                              </Badge>
                            </TableCell>
                            <TableCell className={SHOW_MODELS_FROM}>
                              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                                {s.modelIds && s.modelIds.length > 0 ? (
                                  s.modelIds.map((m) => (
                                    // 模型名很长：max-w-full + truncate 收在固定列宽内，完整名走 Tooltip
                                    <TooltipRoot key={m}>
                                      <TooltipTrigger
                                        render={
                                          <span className="inline-flex max-w-full min-w-0 items-center gap-1 text-xs text-muted-foreground">
                                            <ProviderIcon
                                              protocol={m}
                                              size={14}
                                              className="shrink-0"
                                            />
                                            <span className="truncate">{m}</span>
                                          </span>
                                        }
                                      />
                                      <TooltipContent
                                        side="top"
                                        align="start"
                                        className="max-w-xs break-all"
                                      >
                                        {m}
                                      </TooltipContent>
                                    </TooltipRoot>
                                  ))
                                ) : (
                                  <span className="text-muted-foreground">—</span>
                                )}
                              </div>
                            </TableCell>
                            <TableCell className="w-[140px]">
                              <div className="flex items-center justify-center gap-1">
                                <DemoAddButton
                                  sessionId={s.id}
                                  inDemo={isInDemo(s.id)}
                                  pending={isPending(s.id)}
                                  loginEnabled={loginEnabled}
                                  onToggle={toggle}
                                />
                                {!isDemo() && (
                                  <SessionActionButton
                                    icon={Share2}
                                    active={!!s.shareID}
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      openShare(s);
                                    }}
                                    aria-label={
                                      s.shareID
                                        ? t("session_detail.manage_share_aria")
                                        : t("session_detail.share_aria")
                                    }
                                  />
                                )}
                                <DeleteIconButton
                                  locked={isDemo()}
                                  disabled={
                                    deleteConfirm.loading && deleteConfirm.target?.id === s.id
                                  }
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    deleteConfirm.openDelete(s);
                                  }}
                                  aria-label={t("sessions.delete_aria")}
                                />
                              </div>
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                )}

                <PaginationBar
                  pageInfo={pageInfo}
                  onChange={(page, pageSize) => refresh(page, pageSize)}
                  totalLabel={t("pagination.sessions")}
                />
              </>
            )}
          </CardContent>
        </Card>

        {shareSession && (
          <ShareDialog
            sessionId={shareSession.sessionId}
            existingShareID={shareSession.existingShareID}
            onShareCreated={handleShareCreated}
            open
            onOpenChange={(open) => {
              if (!open) setShareSession(null);
            }}
          />
        )}

        <DeleteConfirmDialog
          {...deleteConfirm.dialogProps}
          title={t("sessions.delete_dialog_title")}
          description={t("sessions.delete_dialog_desc").replace(
            "{name}",
            deleteConfirm.target
              ? truncateText(
                  (
                    deleteConfirm.target.summary ||
                    t("sessions.untitled_session").replace("{id}", String(deleteConfirm.target.id))
                  )
                    .replace(/\s+/g, " ")
                    .trim(),
                  60,
                )
              : "",
          )}
          confirmLabel={t("common.delete")}
          loadingLabel={t("common.deleting")}
        />

        <DeleteConfirmDialog
          open={batchDeleteConfirmOpen}
          onOpenChange={setBatchDeleteConfirmOpen}
          title={t("sessions.batch_delete_title")}
          description={t("sessions.batch_delete_desc").replace("{count}", String(selected.size))}
          confirmLabel={`${t("common.delete")} ${selected.size}`}
          loadingLabel={t("common.deleting")}
          loading={batchDeleting}
          onConfirm={handleBatchDelete}
        />
      </div>
    </PermissionGuard>
  );
}
