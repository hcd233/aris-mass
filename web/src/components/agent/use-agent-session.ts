"use client";

import { useCallback, useMemo, useSyncExternalStore } from "react";
import { useAutoRefresh } from "@/hooks/use-auto-refresh";
import { agentSelectionKey } from "@/lib/agent-selection";
import { api } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import { getSessionVersion, isTokenChange } from "@/lib/token-store";
import type {
  AgentMachine,
  AgentSelection,
  AgentTarget,
  AgentTaskInput,
  AgentTaskReason,
  AgentTaskSummary,
} from "@/lib/types";
import { loadCatalog, selectedMachine, targetChanged, type AgentCatalog } from "./catalog";
import {
  checkReceipt,
  createPendingOperations,
  pendingReason,
  waitForShortTask,
  type Management,
  type PendingInput,
} from "./pending-operations";
import { errorCode, isGeneration, matchesTask, waitForRetry } from "./recovery";
import {
  asTarget,
  emptySelection,
  readSelection,
  sameTarget,
  saveSelection,
  selectionIds,
  targetKey,
} from "./selection";
import { createSessionDrafts } from "./session-drafts";
import { lookupReplay, SessionReader } from "./session-reader";
import { createTranscript, type TranscriptState } from "./transcript";

interface RowIssue extends Pick<AgentTarget, "machineId" | "harness"> {
  reason: "target_changed" | "history_changed" | "verifying" | "inspect";
  catalogId?: string;
}

export interface AgentSessionView {
  rowIssues?: ReadonlyMap<string, RowIssue>;
  selection: AgentSelection;
  machines: AgentMachine[];
  catalog: AgentCatalog | null;
  catalogStatus: "idle" | "loading" | "ready" | "error";
  transcript: TranscriptState | null;
  task: AgentTaskSummary | null;
  status:
    | "loading"
    | "idle"
    | "offline"
    | "readonly"
    | "waiting"
    | "posting"
    | "verifying"
    | "inspect"
    | "queued"
    | "following"
    | "history"
    | "reconnecting"
    | "paused"
    | "error";
  reason: AgentTaskReason | null;
  busy: boolean;
  draft: string;
  setDraft(text: string): void;
  select(target: AgentSelection): void;
  submit(input: AgentTaskInput): Promise<void>;
  reconnect(): void;
  refresh(): Promise<void>;
  acknowledge(): void;
}

const initial = {
  rowIssues: undefined,
  selection: emptySelection,
  machines: [],
  catalog: null,
  catalogStatus: "idle",
  transcript: null,
  task: null,
  status: "loading",
  reason: null,
  busy: true,
  draft: "",
} as const;

/** 每次挂载只持有一个账号、一个当前目标读者。切换目标时以新 signal 标记视图版本。 */
export function createAgentSession(userId: number) {
  const drafts = createSessionDrafts();
  const pending = createPendingOperations(userId, {
    isCurrent: () => !!notify && version === getSessionVersion(),
    issue: setRowIssue,
    resolved: resolvePending,
  });
  let reader = new SessionReader();
  let notify: (() => void) | undefined;
  let version: number | null = null;
  let restored = false;
  let view: AgentSessionView = {
    ...initial,
    machines: [],
    setDraft,
    select,
    submit,
    refresh() {
      if (!reader.following && (targetChanged(view) || reader.historyRequest === "failed"))
        reader.historyRequest = "idle";
      return refresh();
    },
    reconnect,
    acknowledge,
  };

  function update(changes: Partial<AgentSessionView>) {
    view = { ...view, ...changes };
    notify?.();
  }

  function remember() {
    if (version === getSessionVersion()) saveSelection(userId, view.selection);
  }

  function matchesCatalog({ machineId, harness }: Pick<AgentSelection, "machineId" | "harness">) {
    return machineId === view.selection.machineId && harness === view.selection.harness;
  }

  function setRowIssue(target: AgentTarget, cause?: AgentTaskReason | "inspect" | "verifying") {
    const selection = { ...target, taskId: null };
    const key = targetKey(selection);
    const reason =
      cause === "target_changed" ||
      cause === "history_changed" ||
      cause === "verifying" ||
      cause === "inspect"
        ? cause
        : undefined;
    const catalogId =
      (reason === "target_changed" || reason === "history_changed") && matchesCatalog(target)
        ? view.catalog?.catalogId
        : undefined;
    const old = view.rowIssues?.get(key);
    if (old?.reason === reason && old?.catalogId === catalogId) return;
    const rowIssues = new Map(view.rowIssues);
    const { machineId, harness } = target;
    if (reason) rowIssues.set(key, { machineId, harness, reason, catalogId });
    else rowIssues.delete(key);
    update({ rowIssues });
  }

  function observeCreation(task: AgentTaskSummary) {
    // 当前任务等 bound 再迁移，仍在等回执的任务先核对原稿是否已受理。
    if (task.taskId !== view.selection.taskId && !pending.has(task.taskId)) drafts.observe(task);
  }

  function resolvePending(task: AgentTaskSummary, input?: PendingInput) {
    if (input && "text" in input) acceptGeneration(input, task.sessionId);
    observeCreation(task);
    if (!task.sessionId) return;
    const target = { ...task, sessionId: task.sessionId };
    if (task.action !== "rename" && task.action !== "archive") {
      if (task.reason === "history_changed" || task.reason === "target_changed")
        setRowIssue(target, task.reason);
      return;
    }
    if (task.state === "succeeded") {
      finishManagement(target, task.action, input?.action === "rename" ? input.title : undefined);
    } else {
      const reason = task.reason ?? "interrupted";
      setRowIssue(target, reason);
      if (sameTarget(view.selection, target)) update({ reason });
    }
  }

  function acceptGeneration(
    input: Extract<AgentTaskInput, { action: "send" | "create" }>,
    sessionId?: string,
  ) {
    if (input.action === "send") setRowIssue(input);
    if (drafts.accept(input, sessionId) === targetKey(view.selection)) update({ draft: "" });
  }

  function setDraft(text: string) {
    if (!notify || !view.selection.workspaceId) return;
    drafts.set(view.selection, text);
    update({ draft: text });
  }

  function resetReader() {
    reader.abort();
    pending.reset();
  }

  function select(input: AgentSelection) {
    const selection = selectionIds(input);
    if (selection.workspaceId && !selection.sessionId && !selection.taskId)
      selection.taskId = pending.pendingCreate(selection);
    if (
      !notify ||
      version !== getSessionVersion() ||
      targetKey(selection) === targetKey(view.selection)
    )
      return;
    if (selection.machineId && !selectedMachine(view.machines, selection).machine?.online) return;
    changeSelection(selection);
  }

  function changeSelection(selection: AgentSelection) {
    const sameCatalog = matchesCatalog(selection);
    resetReader();
    reader = new SessionReader();
    update({
      ...initial,
      selection,
      rowIssues: view.rowIssues,
      machines: view.machines,
      catalog: sameCatalog ? view.catalog : null,
      draft: drafts.select(selection),
    });
    remember();
    void refresh();
  }

  function bind(selection: AgentSelection) {
    update({ selection, draft: drafts.select(selection, view.selection) });
    remember();
  }

  function publishCatalog(catalog: AgentCatalog) {
    const rowIssues = new Map(view.rowIssues);
    let { reason } = view;
    for (const [key, issue] of rowIssues) {
      if (!matchesCatalog(issue) || issue.reason === "verifying" || issue.reason === "inspect")
        continue;
      // 重开时可能先拿到失败摘要。首次完整清单仅记录版本，下一版才能解除禁写。
      if (!issue.catalogId) rowIssues.set(key, { ...issue, catalogId: catalog.catalogId });
      else if (issue.catalogId !== catalog.catalogId) {
        rowIssues.delete(key);
        if (key === targetKey(view.selection) && reason === issue.reason) reason = null;
      }
    }
    update({ catalog, catalogStatus: "ready", rowIssues, reason });
  }

  async function refreshMachines(signal: AbortSignal) {
    for (let attempt = 0; ; attempt++) {
      const machines = await api.listAgentMachines(signal);
      signal.throwIfAborted();
      for (const machine of machines) machine.activeTasks.forEach(observeCreation);
      const { machine, harness } = selectedMachine(machines, view.selection);
      if (!machine || !harness?.catalogId || !harness.parts) {
        update({ machines, catalog: null, catalogStatus: "idle" });
        return;
      }
      if (harness.catalogId === view.catalog?.catalogId) {
        update({ machines, catalogStatus: "ready" });
        return;
      }
      update({ machines, catalogStatus: "loading" });
      try {
        const catalog = await loadCatalog(machine.machineId, harness, signal);
        signal.throwIfAborted();
        publishCatalog(catalog);
        return;
      } catch (error) {
        signal.throwIfAborted();
        if (!attempt && errorCode(error) === BusinessErrorCode.ResourceLocked) continue;
        update({ catalogStatus: "error" });
        return;
      }
    }
  }

  // 操作已由本机确认。刷新失败只能标记目录过期，不能把成功的操作改判为失败。
  async function afterAction() {
    const read = reader.beginRefresh();
    try {
      await refreshMachines(read);
      return !read.aborted;
    } catch {
      if (!read.aborted) update({ catalogStatus: "error" });
      return false;
    }
  }

  function ready() {
    update({ status: reader.readyStatus(view), busy: false });
  }

  async function refresh(readOnly = false) {
    const { signal } = reader;
    if (!notify || signal.aborted || version !== getSessionVersion()) return;
    const read = reader.beginRefresh();
    try {
      const checked = pending.size ? await pending.verify(view, reader.following, read) : undefined;
      read.throwIfAborted();
      if (checked?.resetHistory) reader.historyRequest = "idle";
      await refreshMachines(read);
      read.throwIfAborted();
      if (await reader.checkActive(read)) return;
      read.throwIfAborted();
      if (reader.following || signal.aborted) return;
      const { selection, transcript } = view;
      const { machine } = selectedMachine(view.machines, selection);
      if (checked?.history) {
        const { task, input } = checked.history;
        pending.complete(task.taskId);
        if (!machine?.activeTasks.some((t) => isGeneration(t) && matchesTask(selection, t))) {
          const state = createTranscript(input, transcript);
          reader.start(task.action, readOnly);
          void follow(task, state, signal).catch((error) => failed(signal, error));
          return;
        }
      }
      const input = reader.historyInput(view);
      const recovery = {
        selection,
        activeTasks: machine?.activeTasks ?? [],
        memory: transcript,
        verified: checked?.verified,
        canReadHistory: !!input && !readOnly,
      };
      const decision = await lookupReplay(recovery, read);
      read.throwIfAborted();
      if (reader.following || signal.aborted) return;
      if (decision.kind === "wait" && decision.taskId) {
        update({ status: "waiting", busy: true });
        return;
      }
      if (decision.kind === "subscribe") {
        const { task, after } = decision;
        if (task.taskId === reader.expiredTaskId) {
          update({ status: "error", busy: false });
          return;
        }
        if (view.task?.taskId !== task.taskId || !transcript?.terminal) {
          reader.start(task.action, readOnly);
          const state = after && transcript ? transcript : createTranscript(task, transcript);
          void follow(task, state, signal).catch((error) => failed(signal, error));
          return;
        }
      } else if (
        (decision.kind === "readonly" || decision.kind === "history") &&
        selection.sessionId &&
        selection.taskId
      ) {
        bind({ ...selection, taskId: null });
        update({ task: null, transcript: null, reason: null });
        reader.historyRequest = "idle";
      }
      if (input && !readOnly && (decision.kind === "history" || decision.kind === "subscribe")) {
        void startHistory(input, signal);
      } else ready();
    } catch (error) {
      if (read.aborted) return;
      update({ catalogStatus: "error" });
      if (!reader.following) failed(signal, error);
    }
  }

  function failed(signal: AbortSignal, error: unknown, submittedId?: string) {
    if (signal.aborted) return;
    reader.following = false;
    if (submittedId ? pending.has(submittedId) : pending.hasCurrent(view.selection)) {
      const id = pending.inspectId;
      update({
        status: id && pending.has(id) ? "inspect" : "verifying",
        acknowledge: () => acknowledge(id),
        busy: true,
      });
    } else if (
      errorCode(error) === BusinessErrorCode.NotFound &&
      view.selection.taskId &&
      view.transcript &&
      !view.transcript.terminal
    ) {
      reader.expiredTaskId = view.selection.taskId;
      bind({ ...view.selection, taskId: null });
      update({ task: null, transcript: null, status: "loading", busy: true });
      void refresh(reader.manualReconnect);
    } else {
      update({ status: "error", busy: false });
    }
  }

  function startHistory(input: AgentTaskInput, signal: AbortSignal) {
    return execute(input, signal).catch(() => {
      /* 旧窗口仍可读取，失败状态由 submit 保留。 */
    });
  }

  function reconnect() {
    if (!reader.reconnect()) void refresh(true);
  }

  function acknowledge(id?: string) {
    if (view.status !== "inspect" || !id || pending.inspectId !== id) return;
    const input = pending.complete(id);
    if (input?.action === "history" && input.before === undefined) reader.historyRequest = "failed";
    if (input && input.action !== "create" && input.action !== "history") setRowIssue(input);
    if (id === view.selection.taskId) bind({ ...view.selection, taskId: null });
    void refresh(true);
  }

  async function follow(task: AgentTaskSummary, state: TranscriptState, signal: AbortSignal) {
    const generation = isGeneration(task);
    const history = task.action === "history";
    function publish(next: TranscriptState, summary: AgentTaskSummary) {
      if (!generation) return;
      if (
        view.selection.taskId !== next.taskId ||
        view.selection.sessionId !== next.target.sessionId
      )
        bind({ ...next.target, taskId: next.taskId });
      update({ transcript: next, task: summary });
    }
    publish(state, task);
    update({
      busy: true,
      status: history ? "history" : task.state === "queued" ? "queued" : "following",
    });
    const result = await reader.read(task, state, publish, (status) => {
      if (view.status !== status) update({ status });
    });
    signal.throwIfAborted();
    if (generation) publish(result, task);
    const target = asTarget(view.selection);
    if (target && (result.reason === "history_changed" || result.reason === "target_changed"))
      setRowIssue(target, result.reason);
    if (history && result.reason && !result.prepend) reader.historyRequest = "failed";
    if (history && !result.reason) {
      if (target && !result.prepend) setRowIssue(target);
      update({
        transcript: result,
        reason: !view.transcript || targetChanged(view) ? null : view.reason,
      });
    }
    if (generation || (result.reason && !view.reason)) update({ reason: result.reason });
    if (!generation && !history) return result;
    let synced = await afterAction();
    signal.throwIfAborted();
    // 新建的临时清单行没有能力。给 CLI 一次重扫时间，之后仍由常规刷新接管。
    if (
      synced &&
      task.action === "create" &&
      !result.reason &&
      !reader.manualReconnect &&
      view.selection.sessionId &&
      view.catalogStatus === "ready" &&
      selectedMachine(view.machines, view.selection).machine?.online &&
      view.catalog?.sessions.some(
        (s) =>
          s.workspaceId === view.selection.workspaceId &&
          s.sessionId === view.selection.sessionId &&
          s.capabilities?.length === 0,
      )
    ) {
      await waitForRetry(signal, 1000);
      synced = await afterAction();
      signal.throwIfAborted();
    }
    reader.following = false;
    const input =
      synced && generation && !reader.manualReconnect ? reader.historyInput(view) : null;
    if (input) await startHistory(input, signal);
    else ready();
    return result;
  }

  async function post(input: AgentTaskInput, signal: AbortSignal, selected: boolean) {
    const generation = input.action === "send" || input.action === "create";
    const previous = view.selection;
    pending.record(input);
    if (generation) bind({ ...previous, taskId: input.taskId });
    let task: AgentTaskSummary;
    try {
      task = await api.submitAgentTask(input, signal);
    } catch (error) {
      signal.throwIfAborted();
      if (version !== getSessionVersion()) throw error;
      const code = errorCode(error);
      if (code && code !== BusinessErrorCode.Internal) {
        pending.complete(input.taskId);
        if (generation) bind(previous);
        throw error;
      }
      if (input.action !== "rename" && input.action !== "archive") update({ status: "verifying" });
      task = await pending.query(input.taskId, signal, selected);
    }
    signal.throwIfAborted();
    checkReceipt(input, task);
    // 行操作收到受理回执后还需确认终态，摘要断开时仍须用原 ID 核实。
    if (input.action !== "rename" && input.action !== "archive") pending.complete(input.taskId);
    if (generation) acceptGeneration(input, task.sessionId);
    return task;
  }

  async function manage(input: Management, task: AgentTaskSummary, signal: AbortSignal) {
    const selected = sameTarget(view.selection, input);
    let title = input.action === "rename" ? input.title : undefined;
    let reason: AgentTaskReason | null = null;
    if (selected) {
      const result = await follow(task, createTranscript(task), signal);
      title = result.title ?? title;
      reason = result.reason;
    } else {
      task = await waitForShortTask(task, signal);
      if (task.state !== "succeeded") reason = task.reason ?? "interrupted";
    }
    signal.throwIfAborted();
    pending.complete(input.taskId);
    if (selected) reader.following = false;
    if (reason) {
      setRowIssue(input, reason);
      if (selected) update({ reason });
      throw new Error(reason);
    }
    finishManagement(input, input.action, title);
    if (signal.aborted) return;
    await afterAction();
    if (selected && !signal.aborted) ready();
  }

  function finishManagement(target: AgentTarget, action: "rename" | "archive", title?: string) {
    setRowIssue(target);
    const { catalog } = view;
    if (catalog && matchesCatalog(target)) {
      const sessions = catalog.sessions.flatMap((s) => {
        if (s.sessionId !== target.sessionId || s.workspaceId !== target.workspaceId) return [s];
        return action === "archive" ? [] : [{ ...s, title: title ?? s.title }];
      });
      update({ catalog: { ...catalog, sessions } });
    }
    if (action === "archive") {
      drafts.set({ ...target, taskId: null }, "");
      if (sameTarget(view.selection, target))
        changeSelection({ ...view.selection, workspaceId: null, sessionId: null, taskId: null });
    }
  }

  async function execute(input: AgentTaskInput, signal: AbortSignal) {
    const row = input.action === "rename" || input.action === "archive";
    const selected = !row || sameTarget(view.selection, input);
    if (selected) {
      reader.cancelRefresh();
      reader.start(input.action);
      update({
        status: "posting",
        busy: true,
        reason: input.action === "history" ? view.reason : null,
      });
    }
    try {
      const task = await post(input, signal, selected);
      signal.throwIfAborted();
      if (row) {
        await manage(input, task, signal);
      } else {
        const result = await follow(task, createTranscript(input, view.transcript), signal);
        if (result.reason) throw new Error(result.reason);
      }
    } catch (error) {
      if (!signal.aborted) {
        if (input.action === "history" && input.before === undefined && !pending.has(input.taskId))
          reader.historyRequest = "failed";
        if (selected) failed(signal, error, input.taskId);
        else if (row && pending.has(input.taskId)) setRowIssue(input, pendingReason(error));
        if (errorCode(error) === BusinessErrorCode.ResourceLocked) void refresh();
      }
      throw error;
    }
  }

  function submit(input: AgentTaskInput) {
    return pending.submit(view, input, () => execute(input, reader.signal));
  }

  function subscribe(listener: () => void, confirmedVersion?: number | null) {
    if (!Number.isSafeInteger(userId) || userId <= 0) return () => {};
    const stored = getSessionVersion();
    version = confirmedVersion === undefined ? stored : confirmedVersion;
    if (version !== stored) return () => {};
    notify = listener;
    reader = new SessionReader();
    // 共享定位只用于首次打开。同账号续期时，其他标签页可能已选了不同会话。
    let selection = view.selection;
    if (!restored) {
      const saved = readSelection(userId);
      selection = saved.selection;
      pending.restore(saved.pendingTaskIds);
      restored = true;
    }
    update({
      ...initial,
      rowIssues: view.rowIssues,
      selection,
      machines: [],
      draft: drafts.select(selection),
    });
    const key = agentSelectionKey(userId);
    const logout = () => {
      resetReader();
      restored = false;
      drafts.clear();
      pending.restore([]);
      update({ ...initial, machines: [] });
      notify = undefined;
    };
    const onStorage = (event: StorageEvent) => {
      if ((event.key === key || event.key === null) && event.newValue === null) logout();
      else if (isTokenChange(event) && version !== getSessionVersion()) {
        // 先中止旧读写。身份复核后同一账号重订阅可继续使用内存草稿。
        resetReader();
        update({ ...initial, rowIssues: view.rowIssues, machines: [], selection: view.selection });
        notify = undefined;
      }
    };
    window.addEventListener(key, logout);
    window.addEventListener("storage", onStorage);
    void refresh();
    return () => {
      window.removeEventListener(key, logout);
      window.removeEventListener("storage", onStorage);
      notify = undefined;
      resetReader();
    };
  }

  return { subscribe, getSnapshot: () => view, refresh };
}

export function useAgentSession(userId: number, version: number | null): AgentSessionView {
  const session = useMemo(() => createAgentSession(userId), [userId]);
  const subscribe = useCallback(
    (notify: () => void) => session.subscribe(notify, version),
    [session, version],
  );
  useAutoRefresh(userId > 0 && version !== null ? 15_000 : 0, session.refresh);
  return useSyncExternalStore(subscribe, session.getSnapshot, session.getSnapshot);
}
