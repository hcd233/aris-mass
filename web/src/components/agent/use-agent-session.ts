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
import {
  canSubmit,
  loadCatalog,
  selectedMachine,
  targetChanged,
  type AgentCatalog,
} from "./catalog";
import {
  errorCode,
  isGeneration,
  isRunning,
  matchesTask,
  readTask,
  resolveReplay,
  waitForRetry,
  type ActiveReader,
} from "./recovery";
import {
  asTarget,
  emptySelection,
  readSelection,
  sameTarget,
  saveSelection,
  selectionIds,
  targetKey,
} from "./selection";
import { createTranscript, type TranscriptState } from "./transcript";

// 重开后只能从摘要恢复操作及目标，没有重命名时输入的标题。
type Management = AgentTarget & { action: "rename" | "archive"; taskId: string; title?: string };
type PendingInput = AgentTaskInput | Management;
interface RowIssue extends Pick<AgentTarget, "machineId" | "harness"> {
  reason: "target_changed" | "history_changed" | "verifying" | "inspect";
  catalogId?: string;
}

function pendingReason(error: unknown) {
  return errorCode(error) === BusinessErrorCode.NotFound ? "inspect" : "verifying";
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
  const drafts = new Map<string, string>();
  // 原操作仅在内存保留到核实回执，翻页需要原 before，发送需要判断草稿是否已改写。
  const pending = new Map<string, PendingInput | undefined>();
  let inspectId: string | undefined;
  const submissions = new Map<
    string,
    { taskId: string; action: AgentTaskInput["action"]; request: Promise<void> }
  >();
  let current = new AbortController();
  let metadata: AbortController | undefined;
  let notify: (() => void) | undefined;
  let version: number | null = null;
  let restored = false;
  let resume: (() => void) | undefined;
  let following = false;
  let reader: ActiveReader | undefined;
  let historyRequest: "idle" | "requested" | "failed" = "idle";
  let manualReconnect = false;
  let expiredTaskId: string | null = null;
  let view: AgentSessionView = {
    ...initial,
    machines: [],
    setDraft,
    select,
    submit,
    refresh() {
      if (!following && (targetChanged(view) || historyRequest === "failed"))
        historyRequest = "idle";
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
    if (version === getSessionVersion()) saveSelection(userId, view.selection, [...pending.keys()]);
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

  function otherRow(input?: PendingInput) {
    if (!input || input.action === "history") return;
    if (input.action === "create")
      return view.selection.taskId === input.taskId ? undefined : input;
    if (!sameTarget(view.selection, input)) return input;
  }

  function acceptGeneration(input: Extract<AgentTaskInput, { action: "send" | "create" }>) {
    const key = targetKey(input.action === "create" ? { ...input, sessionId: null } : input);
    if (input.action === "send") setRowIssue(input);
    if (drafts.get(key) !== input.text) return;
    drafts.delete(key);
    if (key === targetKey(view.selection)) update({ draft: "" });
  }

  function setDraft(text: string) {
    if (!notify || !view.selection.workspaceId) return;
    const key = targetKey(view.selection);
    if (text) drafts.set(key, text);
    else drafts.delete(key);
    update({ draft: text });
  }

  function resetReader() {
    current.abort();
    metadata?.abort();
    submissions.clear();
    inspectId = undefined;
    resume = undefined;
    following = false;
    reader = undefined;
    historyRequest = "idle";
    manualReconnect = false;
    expiredTaskId = null;
  }

  function select(input: AgentSelection) {
    const selection = selectionIds(input);
    if (selection.workspaceId && !selection.sessionId && !selection.taskId) {
      for (const operation of pending.values()) {
        if (
          operation?.action === "create" &&
          sameTarget(selection, { ...operation, sessionId: null })
        ) {
          selection.taskId = operation.taskId;
          break;
        }
      }
    }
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
    current = new AbortController();
    update({
      ...initial,
      selection,
      rowIssues: view.rowIssues,
      machines: view.machines,
      catalog: sameCatalog ? view.catalog : null,
      draft: drafts.get(targetKey(selection)) ?? "",
    });
    remember();
    void refresh();
  }

  function bind(selection: AgentSelection) {
    const previous = targetKey(view.selection);
    const key = targetKey(selection);
    if (previous !== key) {
      drafts.delete(previous);
      if (view.draft) drafts.set(key, view.draft);
    }
    update({ selection });
    remember();
  }

  function beginRefresh() {
    metadata?.abort();
    metadata = new AbortController();
    return metadata.signal;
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
    const read = beginRefresh();
    try {
      await refreshMachines(read);
      return !read.aborted;
    } catch {
      if (!read.aborted) update({ catalogStatus: "error" });
      return false;
    }
  }

  function historyInput() {
    const target = asTarget(view.selection);
    if (!target || historyRequest !== "idle") return null;
    const input = { ...target, action: "history", taskId: crypto.randomUUID() } as const;
    return canSubmit({ ...view, busy: false }, input) ? input : null;
  }

  function ready() {
    const { machine } = selectedMachine(view.machines, view.selection);
    const status =
      view.selection.machineId && !machine?.online
        ? "offline"
        : historyRequest === "failed"
          ? "error"
          : view.selection.sessionId && historyRequest === "idle" && !historyInput()
            ? "readonly"
            : "idle";
    update({ status, busy: false });
  }

  async function queryPending(id: string, signal: AbortSignal, selected = true) {
    try {
      const task = await api.getAgentTask(id, signal);
      signal.throwIfAborted();
      if (inspectId === id) inspectId = undefined;
      return task;
    } catch (error) {
      signal.throwIfAborted();
      if (selected && errorCode(error) === BusinessErrorCode.NotFound) inspectId ??= id;
      throw error;
    }
  }

  // 其他行每次刷新只查一次原 ID。即使请求一直挂起也不阻塞当前目标的读写。
  async function verifyOtherRow(
    input: Exclude<PendingInput, { action: "history" }>,
    signal: AbortSignal,
  ) {
    try {
      const task = await queryPending(input.taskId, signal, false);
      signal.throwIfAborted();
      checkReceipt(input, task);
      if (input.action === "send" || input.action === "create") {
        pending.delete(input.taskId);
        acceptGeneration(input);
        remember();
        return;
      }
      if (isRunning(task)) {
        setRowIssue(input, "verifying");
        return;
      }
      pending.delete(input.taskId);
      remember();
      if (task.state === "succeeded") {
        finishManagement(input, input.action, input.action === "rename" ? input.title : undefined);
      } else setRowIssue(input, task.reason);
    } catch (error) {
      if (!signal.aborted && input.action !== "create") setRowIssue(input, pendingReason(error));
    }
  }

  async function verifyPending(signal: AbortSignal) {
    let verified: AgentTaskSummary | undefined;
    let history: { task: AgentTaskSummary; input: AgentTaskInput } | undefined;
    const posting = new Set(Array.from(submissions.values(), (s) => s.taskId));
    // 人工确认期间，刷新只能重新核实界面上这一项。
    const inspecting = inspectId;
    for (const [id, input] of [...pending]) {
      if (posting.has(id) || (inspecting && id !== inspecting)) continue;
      const other = otherRow(input);
      if (other) {
        void verifyOtherRow(other, signal);
        continue;
      }
      if (following) continue;
      let task = await queryPending(id, signal);
      signal.throwIfAborted();
      if (input) checkReceipt(input, task);
      const selected = matchesTask(view.selection, task);
      if (!input && isRunning(task)) {
        const { machineId, harness, workspaceId, sessionId, action } = task;
        if (sessionId && (action === "rename" || action === "archive")) {
          const operation = { machineId, harness, workspaceId, sessionId, action, taskId: id };
          pending.set(id, operation);
          if (!selected) {
            setRowIssue(operation, "verifying");
            continue;
          }
        }
      }
      if (task.action === "history" && selected) {
        // 摘要没有 before。失去原请求或翻页窗口后，只能重新定位最新一页。
        if (
          input?.action === "history" &&
          (input.before === undefined || input.before === view.transcript?.before)
        ) {
          history = { task, input };
          continue;
        }
        historyRequest = "idle";
      }
      if (!isGeneration(task) && (selected || task.action !== "history")) {
        task = await waitForShortTask(task, signal);
        signal.throwIfAborted();
      }
      pending.delete(id);
      if (input && "text" in input) acceptGeneration(input);
      if (
        isGeneration(task) &&
        selected &&
        (!view.selection.taskId || id === view.selection.taskId)
      ) {
        verified = task;
      } else if ((task.action === "rename" || task.action === "archive") && task.sessionId) {
        if (task.state === "succeeded") {
          finishManagement(
            { ...task, sessionId: task.sessionId },
            task.action,
            input?.action === "rename" ? input.title : undefined,
          );
          signal.throwIfAborted();
        } else {
          const reason = task.reason ?? "interrupted";
          setRowIssue({ ...task, sessionId: task.sessionId }, reason);
          if (selected) update({ reason });
        }
      }
      remember();
    }
    return { verified, history };
  }

  async function refresh(readOnly = false) {
    const { signal } = current;
    if (!notify || signal.aborted || version !== getSessionVersion()) return;
    const read = beginRefresh();
    try {
      const checked = pending.size ? await verifyPending(read) : undefined;
      read.throwIfAborted();
      await refreshMachines(read);
      read.throwIfAborted();
      if (reader) {
        const active = reader;
        const summary = await api.getAgentTask(active.taskId, read);
        if (!read.aborted && active === reader) active.check(summary);
        return;
      }
      if (following || signal.aborted) return;
      const { selection, transcript } = view;
      const { machine } = selectedMachine(view.machines, selection);
      if (checked?.history) {
        const { task, input } = checked.history;
        pending.delete(task.taskId);
        remember();
        if (!machine?.activeTasks.some((t) => isGeneration(t) && matchesTask(selection, t))) {
          const state = createTranscript(input, transcript);
          historyRequest = "requested";
          following = true;
          manualReconnect = readOnly;
          void follow(task, state, signal).catch((error) => failed(signal, error));
          return;
        }
      }
      const input = historyInput();
      const recovery = {
        selection,
        activeTasks: machine?.activeTasks ?? [],
        memory: transcript,
        verified: checked?.verified,
        canReadHistory: !!input && !readOnly,
      };
      let decision = resolveReplay(recovery);
      if (decision.kind === "wait" && decision.taskId) {
        const task = await api.getAgentTask(decision.taskId, read);
        read.throwIfAborted();
        if (isRunning(task)) {
          update({ status: "waiting", busy: true });
          return;
        }
        recovery.activeTasks = recovery.activeTasks.filter((t) => t.taskId !== task.taskId);
        decision = resolveReplay(recovery);
      }
      if (decision.kind === "verify") {
        const task = await api.getAgentTask(decision.taskId, read);
        read.throwIfAborted();
        if (!matchesTask(selection, task)) throw new Error("Agent task target changed");
        decision = resolveReplay({ ...recovery, verified: task });
      } else if (decision.kind === "latest") {
        const latest = await api.getLatestAgentTask(decision.target, read);
        read.throwIfAborted();
        decision = resolveReplay({ ...recovery, latest });
      }
      if (following || signal.aborted) return;
      if (decision.kind === "subscribe") {
        const { task, after } = decision;
        if (task.taskId === expiredTaskId) {
          update({ status: "error", busy: false });
          return;
        }
        if (view.task?.taskId !== task.taskId || !transcript?.terminal) {
          following = true;
          manualReconnect = readOnly;
          historyRequest = "idle";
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
        historyRequest = "idle";
      }
      if (input && !readOnly && (decision.kind === "history" || decision.kind === "subscribe")) {
        void startHistory(input, signal);
      } else ready();
    } catch (error) {
      if (read.aborted) return;
      update({ catalogStatus: "error" });
      if (!following) failed(signal, error);
    }
  }

  function failed(signal: AbortSignal, error: unknown, submittedId?: string) {
    if (signal.aborted) return;
    following = false;
    if (
      submittedId
        ? pending.has(submittedId)
        : [...pending.values()].some((input) => !otherRow(input))
    ) {
      const id = inspectId;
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
      expiredTaskId = view.selection.taskId;
      bind({ ...view.selection, taskId: null });
      update({ task: null, transcript: null, status: "loading", busy: true });
      void refresh(manualReconnect);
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
    if (resume) resume();
    else void refresh(true);
  }

  function acknowledge(id?: string) {
    if (view.status !== "inspect" || !id || inspectId !== id) return;
    inspectId = undefined;
    const input = pending.get(id);
    if (input && input.action !== "create" && input.action !== "history") setRowIssue(input);
    pending.delete(id);
    if (id === view.selection.taskId) bind({ ...view.selection, taskId: null });
    else remember();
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
    const result = await readTask({
      task,
      state,
      signal,
      observe(active) {
        if (!signal.aborted) reader = active;
      },
      progress: (next, summary) => {
        publish(next, summary);
        const status = history ? "history" : "following";
        if (view.status !== status) update({ status });
      },
      reconnect: async (pause) => {
        if (pause) {
          update({ status: "paused" });
          await new Promise<void>((resolve, reject) => {
            const cancel = () => reject(signal.reason);
            signal.addEventListener("abort", cancel, { once: true });
            resume = () => {
              signal.removeEventListener("abort", cancel);
              resume = undefined;
              manualReconnect = true;
              resolve();
            };
          });
        }
        signal.throwIfAborted();
        update({ status: "reconnecting" });
      },
    });
    signal.throwIfAborted();
    if (generation) publish(result, task);
    if (history && !result.reason) {
      const target = asTarget(view.selection);
      if (target) setRowIssue(target);
      update({ transcript: result, reason: targetChanged(view) ? null : view.reason });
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
      !manualReconnect &&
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
    following = false;
    const input = synced && generation && !manualReconnect ? historyInput() : null;
    if (input) await startHistory(input, signal);
    else ready();
    return result;
  }

  function checkReceipt(input: PendingInput, task: AgentTaskSummary) {
    const expected = { ...input, sessionId: input.action === "create" ? null : input.sessionId };
    if (task.action !== input.action || !matchesTask(expected, task))
      throw new Error("Agent task target changed");
  }

  async function post(input: AgentTaskInput, signal: AbortSignal, selected: boolean) {
    const generation = input.action === "send" || input.action === "create";
    const previous = view.selection;
    pending.set(input.taskId, input);
    if (generation) bind({ ...previous, taskId: input.taskId });
    else remember();
    let task: AgentTaskSummary;
    try {
      task = await api.submitAgentTask(input, signal);
    } catch (error) {
      signal.throwIfAborted();
      if (version !== getSessionVersion()) throw error;
      const code = errorCode(error);
      if (code && code !== BusinessErrorCode.Internal) {
        pending.delete(input.taskId);
        if (generation) bind(previous);
        else remember();
        throw error;
      }
      if (input.action !== "rename" && input.action !== "archive") update({ status: "verifying" });
      task = await queryPending(input.taskId, signal, selected);
    }
    signal.throwIfAborted();
    checkReceipt(input, task);
    // 行操作收到受理回执后还需确认终态，摘要断开时仍须用原 ID 核实。
    if (input.action !== "rename" && input.action !== "archive") pending.delete(input.taskId);
    if (generation) acceptGeneration(input);
    remember();
    return task;
  }

  async function waitForShortTask(task: AgentTaskSummary, signal: AbortSignal) {
    while (isRunning(task)) {
      await waitForRetry(signal, 1000);
      const next = await api.getAgentTask(task.taskId, signal);
      signal.throwIfAborted();
      if (
        next.action !== task.action ||
        !matchesTask({ ...task, sessionId: task.sessionId ?? null }, next)
      )
        throw new Error("Agent task target changed");
      task = next;
    }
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
    pending.delete(input.taskId);
    remember();
    if (selected) following = false;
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
      drafts.delete(targetKey({ ...target, taskId: null }));
      if (sameTarget(view.selection, target))
        changeSelection({ ...view.selection, workspaceId: null, sessionId: null, taskId: null });
    }
  }

  async function execute(input: AgentTaskInput, signal: AbortSignal) {
    const row = input.action === "rename" || input.action === "archive";
    const selected = !row || sameTarget(view.selection, input);
    if (selected) {
      metadata?.abort();
      manualReconnect = false;
      following = true;
      if (input.action === "history") historyRequest = "requested";
      else if (!row) historyRequest = "idle";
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
          historyRequest = "failed";
        if (selected) failed(signal, error, input.taskId);
        else if (row && pending.has(input.taskId)) setRowIssue(input, pendingReason(error));
        if (errorCode(error) === BusinessErrorCode.ResourceLocked) void refresh();
      }
      throw error;
    }
  }

  function submit(input: AgentTaskInput) {
    const selected = input.action === "create" ? { ...view.selection, taskId: null } : input;
    const key = targetKey(selected);
    const existing = submissions.get(key);
    if (existing) {
      return existing.action === input.action
        ? existing.request
        : Promise.reject(new Error("Agent target busy"));
    }
    for (const operation of pending.values()) {
      if (
        operation &&
        operation.action !== "history" &&
        operation.action !== "create" &&
        sameTarget(operation, selected)
      )
        return Promise.reject(new Error("busy"));
    }
    if (!notify || version !== getSessionVersion() || !canSubmit(view, input))
      return Promise.reject(new Error("Agent target unavailable"));
    const { signal } = current;
    const request = execute(input, signal).finally(() => {
      if (submissions.get(key)?.request === request) submissions.delete(key);
    });
    submissions.set(key, { taskId: input.taskId, action: input.action, request });
    return request;
  }

  function subscribe(listener: () => void, confirmedVersion?: number | null) {
    if (!Number.isSafeInteger(userId) || userId <= 0) return () => {};
    const stored = getSessionVersion();
    version = confirmedVersion === undefined ? stored : confirmedVersion;
    if (version !== stored) return () => {};
    notify = listener;
    current = new AbortController();
    // 共享定位只用于首次打开。同账号续期时，其他标签页可能已选了不同会话。
    let selection = view.selection;
    if (!restored) {
      const saved = readSelection(userId);
      selection = saved.selection;
      for (const taskId of saved.pendingTaskIds) pending.set(taskId, undefined);
      restored = true;
    }
    update({ ...initial, selection, machines: [], draft: drafts.get(targetKey(selection)) ?? "" });
    const key = agentSelectionKey(userId);
    const logout = () => {
      resetReader();
      restored = false;
      drafts.clear();
      pending.clear();
      update({ ...initial, machines: [] });
      notify = undefined;
    };
    const onStorage = (event: StorageEvent) => {
      if ((event.key === key || event.key === null) && event.newValue === null) logout();
      else if (isTokenChange(event) && version !== getSessionVersion()) {
        // 先中止旧读写。身份复核后同一账号重订阅可继续使用内存草稿。
        resetReader();
        update({ ...initial, machines: [], selection: view.selection });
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
