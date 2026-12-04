"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, ApiError } from "@/lib/api-client";
import { PermissionGuard } from "@/components/permission-guard";
import { useAuth } from "@/lib/auth-context";
import type { APIKeyItem } from "@/lib/types";
import { PageHeader } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { PanelLeft } from "lucide-react";
import { useT } from "@/lib/i18n";
import { toast } from "sonner";
import {
  buildChatBody,
  deriveTitle,
  estimateCost,
  fetchAllPages,
  loadParams,
  loadSessions,
  newMessage,
  newSession,
  selectPersonalKeyID,
  parseSSELine,
  saveParams,
  saveSessions,
  selectableModels,
  truncateAfter,
  upsertSession,
  type ChatUsage,
  type PlaygroundMessage,
  type PlaygroundModelOption,
  type PlaygroundParams,
  type PlaygroundSession,
  type PlaygroundTurnMeta,
} from "./playground-logic";
import { Composer } from "@/components/playground/composer";
import { ConversationView } from "@/components/playground/conversation-view";
import { SessionSidebar } from "@/components/playground/session-sidebar";

const DEFAULT_PARAMS: PlaygroundParams = {
  model: "",
  apiKeyID: null,
  reasoningEffort: "",
};

function PlaygroundPage() {
  const t = useT();
  const { user, isAdmin } = useAuth();
  const userId = user?.id;
  // 解析按用户租户隔离：管理员的模型列表含全部用户，只列本人名下的别名才能调通
  const ownerName = isAdmin() ? user?.name : undefined;

  const [sessions, setSessions] = useState<PlaygroundSession[]>([]);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [preferences, setParams] = useState<PlaygroundParams>(DEFAULT_PARAMS);
  const [models, setModels] = useState<PlaygroundModelOption[]>([]);
  const [keyList, setKeyList] = useState<{ userId: number; items: APIKeyItem[] } | null>(null);
  // 换帐号或首次加载时，列表验证前不能用存储中的 Key 发起请求。
  const keysLoaded = keyList !== null && keyList.userId === userId;
  const keys = keysLoaded ? keyList.items : [];
  const params = useMemo(
    () => (keysLoaded ? preferences : { ...preferences, apiKeyID: null }),
    [keysLoaded, preferences],
  );
  const [sending, setSending] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const abortRef = useRef<AbortController | null>(null);
  const contextLengths = useMemo(
    () => Object.fromEntries(models.map((m) => [m.alias, m.contextLength])),
    [models],
  );

  // 本地会话/参数初始化（一次）
  /* eslint-disable react-hooks/set-state-in-effect -- Reading localStorage requires setting state in effect on mount */
  useEffect(() => {
    const loaded = loadSessions();
    const next = loaded.length > 0 ? loaded : [newSession()];
    setSessions(next);
    setActiveId(next[0].id);
    setParams({ ...DEFAULT_PARAMS, ...(loadParams() ?? {}) });
  }, []);
  /* eslint-enable react-hooks/set-state-in-effect */

  // 模型与 Key 拉取（分页拉全量 + 租户隔离）
  useEffect(() => {
    if (userId === undefined) return;
    let cancelled = false;
    (async () => {
      try {
        const [modelItems, keyItems] = await Promise.all([
          fetchAllPages(async (page, pageSize) => {
            const rsp = await api.listModelsPage({
              page,
              pageSize,
              status: "enabled",
              username: ownerName,
            });
            return { items: rsp.items ?? [], total: rsp.pageInfo?.total ?? 0 };
          }),
          fetchAllPages(async (page, pageSize) => {
            const rsp = await api.listAPIKeys(page, pageSize, undefined, "mine");
            return { items: rsp.keys ?? [], total: rsp.pageInfo?.total ?? 0 };
          }),
        ]);
        if (cancelled) return;
        setModels(
          selectableModels(
            modelItems.map((m) => ({
              alias: m.alias,
              enabled: m.enabled,
              pricing: m.pricing,
              contextLength: m.contextLength,
            })),
          ),
        );
        setKeyList({ userId, items: keyItems });
        setParams((prev) => {
          const next = { ...prev, apiKeyID: selectPersonalKeyID(keyItems, prev.apiKeyID) };
          saveParams(next);
          return next;
        });
      } catch (err) {
        if (!cancelled) {
          setKeyList(null);
          toast.error(t("playground.load_models_error"));
          console.error(err);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [t, userId, ownerName]);

  // 离开页面时中断进行中的流
  useEffect(() => () => abortRef.current?.abort(), []);

  const persist = useCallback(
    (next: PlaygroundSession[]) => {
      if (!saveSessions(next)) toast.error(t("playground.session.save_failed"));
    },
    [t],
  );

  const patchActive = useCallback(
    (patch: (s: PlaygroundSession) => PlaygroundSession) => {
      setSessions((prev) => prev.map((s) => (s.id === activeId ? patch(s) : s)));
    },
    [activeId],
  );

  const patchParams = useCallback((patch: Partial<PlaygroundParams>) => {
    setParams((prev) => {
      const next = { ...prev, ...patch };
      saveParams(next);
      return next;
    });
  }, []);

  /** 以给定上下文发起一次生成；终态统一写 meta 并持久化 */
  const runGenerate = useCallback(
    async (context: PlaygroundMessage[]) => {
      if (!params.model || params.apiKeyID === null) return;
      const pricing = models.find((m) => m.alias === params.model)?.pricing;
      const body = {
        ...buildChatBody(context, params.model, params.reasoningEffort),
        stream_options: { include_usage: true },
      };

      const placeholder = newMessage("assistant", "");
      setSessions((prev) =>
        prev.map((s) => (s.id === activeId ? { ...s, messages: [...context, placeholder] } : s)),
      );
      setSending(true);
      const startAt = Date.now();
      let firstTokenMs: number | undefined;
      let usage: ChatUsage | undefined;
      let pending = "";
      let pendingReasoning = "";
      let raf = 0;
      const flush = () => {
        raf = 0;
        const text = pending;
        const reasoning = pendingReasoning;
        patchActive((s) => ({
          ...s,
          messages: s.messages.map((m) =>
            m.id === placeholder.id ? { ...m, content: text, reasoning } : m,
          ),
        }));
      };
      const finalize = (extra: Partial<PlaygroundTurnMeta>) => {
        if (raf) cancelAnimationFrame(raf);
        const meta: PlaygroundTurnMeta = {
          model: params.model,
          usage,
          firstTokenMs,
          totalMs: Date.now() - startAt,
          cost: usage ? estimateCost(usage, pricing) : null,
          requestSnapshot: body,
          ...extra,
        };
        setSessions((prev) => {
          const next = prev.map((s) =>
            s.id === activeId
              ? {
                  ...s,
                  messages: s.messages.map((m) =>
                    m.id === placeholder.id
                      ? { ...m, content: pending, reasoning: pendingReasoning || undefined, meta }
                      : m,
                  ),
                }
              : s,
          );
          persist(next);
          return next;
        });
        setSending(false);
        abortRef.current = null;
      };

      try {
        const controller = new AbortController();
        abortRef.current = controller;
        await api.playgroundChatStream(
          params.apiKeyID,
          body,
          (line) => {
            const ev = parseSSELine(line);
            if (ev.type === "delta" || ev.type === "reasoning") {
              if (firstTokenMs === undefined) firstTokenMs = Date.now() - startAt;
              if (ev.type === "delta") pending += ev.text;
              else pendingReasoning += ev.text;
              if (!raf) raf = requestAnimationFrame(flush);
            } else if (ev.type === "usage") {
              usage = ev.usage;
            }
          },
          controller.signal,
        );
        finalize({});
      } catch (err) {
        // 续期已在握手阶段处理；最终拒绝（含上游 401）必须在本轮显示，不能留下空白回复。
        const aborted = err instanceof DOMException && err.name === "AbortError";
        if (aborted) {
          finalize({ interrupted: true });
        } else {
          finalize({
            error: {
              status: err instanceof ApiError ? err.status : undefined,
              message: err instanceof Error ? err.message : String(err),
            },
          });
        }
      }
    },
    [activeId, models, params, patchActive, persist],
  );

  const handleSend = useCallback(
    (content: string) => {
      if (!activeId || sending) return;
      const session = sessions.find((s) => s.id === activeId);
      if (!session) return;
      const messages = [...session.messages, newMessage("user", content)];
      const title = session.title || deriveTitle(messages);
      const next = sessions.map((s) => (s.id === activeId ? { ...s, messages, title } : s));
      setSessions(next);
      persist(next);
      void runGenerate(messages);
    },
    [activeId, sending, sessions, persist, runGenerate],
  );

  const handleEditSave = useCallback(
    (index: number, content: string) => {
      const session = sessions.find((s) => s.id === activeId);
      if (!session) return;
      const edited = truncateAfter(session.messages, index).map((m, i) =>
        i === index ? { ...m, content, reasoning: undefined, meta: undefined } : m,
      );
      const next = sessions.map((s) =>
        s.id === activeId ? { ...s, messages: edited, title: deriveTitle(edited) } : s,
      );
      setSessions(next);
      persist(next);
      void runGenerate(edited);
    },
    [activeId, sessions, persist, runGenerate],
  );

  const handleRerun = useCallback(
    (index: number) => {
      // 与 handleSend 同闸门：流进行中不允许再起一轮，否则第二条流会覆盖 abortRef
      if (!activeId || sending) return;
      const session = sessions.find((s) => s.id === activeId);
      if (!session) return;
      const kept = session.messages.filter((_, i) => i !== index);
      const next = sessions.map((s) => (s.id === activeId ? { ...s, messages: kept } : s));
      setSessions(next);
      persist(next);
      void runGenerate(kept);
    },
    [activeId, sending, sessions, persist, runGenerate],
  );

  const handleDelete = useCallback(
    (index: number) => {
      const session = sessions.find((s) => s.id === activeId);
      if (!session) return;
      const kept = session.messages.filter((_, i) => i !== index);
      const next = sessions.map((s) => (s.id === activeId ? { ...s, messages: kept } : s));
      setSessions(next);
      persist(next);
    },
    [activeId, sessions, persist],
  );

  const handleRetry = handleRerun;

  const handleInsertRole = useCallback(
    (role: "system" | "assistant") => {
      patchActive((s) => ({ ...s, messages: [...s.messages, newMessage(role, "")] }));
    },
    [patchActive],
  );

  const handleNewSession = useCallback(() => {
    const s = newSession();
    // 必须用 updater 串行化连续点击；persist 放在 updater 内是为拿到 next 的最小改动，
    // 重复执行只会重复写同一份数据（幂等）。
    setSessions((prev) => {
      const next = upsertSession(prev, s);
      persist(next);
      return next;
    });
    setActiveId(s.id);
    setSidebarOpen(false);
  }, [persist]);

  const handleSelectSession = useCallback((id: string) => {
    setActiveId(id);
    setSidebarOpen(false);
  }, []);

  const handleRenameSession = useCallback(
    (id: string, title: string) => {
      const next = sessions.map((s) => (s.id === id ? { ...s, title } : s));
      setSessions(next);
      persist(next);
    },
    [sessions, persist],
  );

  const handleDeleteSession = useCallback(
    (id: string) => {
      const rest = sessions.filter((s) => s.id !== id);
      const next = rest.length > 0 ? rest : [newSession()];
      setSessions(next);
      persist(next);
      // 删除当前会话后必须把 activeId 指向存活的会话，否则 handleSend/handleRerun
      // 会按旧 id 找不到会话并静默 return，输入区看起来可点却没有任何反应。
      if (id === activeId) setActiveId(next[0].id);
    },
    [sessions, activeId, persist],
  );

  // 活动会话兜底：被删后回退到首项（删除时保底重建，不会为空）
  const active = sessions.find((s) => s.id === activeId) ?? sessions[0];
  if (!active) return null;

  // 负 margin 抵消 dashboard 内容区的 padding，高度锚定到视口：对话区吃掉剩余空间，输入区因此贴底，
  // 而不是悬在页面中部（原 h-[calc(100dvh-13rem)] 硬编码标题区高度，误差约 48px）。
  // < md 时内容区上方还有 3.5rem 的 MobileTopBar，需从视口高度里扣掉。
  return (
    <div className="-mx-4 -mt-4 -mb-4 flex h-[calc(100dvh-3.5rem)] flex-col md:-mx-8 md:-mt-8 md:-mb-8 md:h-[100dvh] lg:-mx-10 lg:-mt-10 lg:-mb-10">
      <div className="flex min-h-0 flex-1 flex-col gap-4 p-4 md:p-8 lg:p-10">
        <PageHeader title={t("playground.title")} description={t("playground.description")} />
        <div className="flex min-h-0 flex-1 gap-4">
          {/* 会话侧栏：lg+ 常驻；< lg 走 Sheet 抽屉 */}
          <aside className="hidden w-60 shrink-0 border-r border-border/60 pr-4 lg:block">
            <SessionSidebar
              sessions={sessions}
              activeId={active.id}
              onSelect={handleSelectSession}
              onNew={handleNewSession}
              onRename={handleRenameSession}
              onDelete={handleDeleteSession}
            />
          </aside>
          {/* 对话主区：与输入区同宽居中，保持单栏可读宽度 */}
          <div className="flex min-w-0 flex-1 justify-center">
            <div className="flex h-full w-full max-w-3xl flex-col">
              <div className="flex items-center gap-2 lg:hidden">
                <Button
                  variant="outline"
                  size="sm"
                  aria-label={t("playground.session.open")}
                  onClick={() => setSidebarOpen(true)}
                >
                  <PanelLeft className="size-4" />
                  {t("playground.session.open")}
                </Button>
              </div>
              <ConversationView
                messages={active.messages}
                contextLengths={contextLengths}
                sending={sending}
                canSuggest={!sending && !!params.model && params.apiKeyID !== null}
                onSuggest={handleSend}
                onEditSave={handleEditSave}
                onDelete={handleDelete}
                onRerun={handleRerun}
                onRetry={handleRetry}
              />
              <Composer
                models={models}
                keys={keys}
                keysLoaded={keysLoaded}
                params={params}
                onParamsChange={patchParams}
                sending={sending}
                disabled={!params.model || params.apiKeyID === null}
                onSend={handleSend}
                onStop={() => abortRef.current?.abort()}
                onInsertRole={handleInsertRole}
              />
            </div>
          </div>
        </div>
        {/* < lg 会话抽屉 */}
        <Sheet open={sidebarOpen} onOpenChange={setSidebarOpen}>
          <SheetContent side="left" className="w-60 sm:max-w-[15rem]">
            <SheetHeader>
              <SheetTitle>{t("playground.session.open")}</SheetTitle>
            </SheetHeader>
            <SessionSidebar
              sessions={sessions}
              activeId={active.id}
              onSelect={handleSelectSession}
              onNew={handleNewSession}
              onRename={handleRenameSession}
              onDelete={handleDeleteSession}
            />
          </SheetContent>
        </Sheet>
      </div>
    </div>
  );
}

export default function PlaygroundPageGuarded() {
  return (
    <PermissionGuard>
      <PlaygroundPage />
    </PermissionGuard>
  );
}
