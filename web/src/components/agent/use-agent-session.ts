"use client";

import { useCallback, useMemo, useSyncExternalStore } from "react";
import { useAutoRefresh } from "@/hooks/use-auto-refresh";
import { agentSelectionKey } from "@/lib/agent-selection";
import { api } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import { getSessionVersion, isTokenChange } from "@/lib/token-store";
import type {
  AgentMachine,
  AgentModelChoice,
  AgentSelection,
  AgentTarget,
  AgentTaskInput,
  AgentTaskReason,
  AgentTaskSummary,
} from "@/lib/types";
import {
  canCompose,
  canSubmit,
  loadCatalog,
  selectedMachine,
  targetChanged,
  type AgentCatalog,
} from "./catalog";
import { resolveModel, type ModelState } from "./model-selection";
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
type Pending = PendingInput | { machineId: string | null; action?: never };
interface RowIssue extends Pick<AgentTarget, "machineId" | "harness"> {
  reason: "target_changed" | "history_changed" | "verifying" | "inspect";
  catalogId?: string;
}

const maxGenerationOrigins = 64;

function generationKey(task: AgentTaskInput | AgentTaskSummary) {
  // create 提交时还未绑定会话，重放时仍按创建任务定位。
  const sessionId = task.action === "create" ? null : task.sessionId;
  return JSON.stringify([task.machineId, task.harness, task.workspaceId, sessionId, task.taskId]);
}

function pendingReason(error: unknown) {
  return errorCode(error) === BusinessErrorCode.NotFound ? "inspect" : "verifying";
}

export interface AgentSessionView extends ModelState {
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
  setModelChoice(choice: AgentModelChoice): void;
  holdLiveMessage(messageId: number): (() => void) | undefined;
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
  const choices = new Map<string, AgentModelChoice>();
  // 原操作仅在内存保留到核实回执，翻页需要原 before，发送需要判断草稿是否已改写。
  const pending = new Map<string, Pending>();
  let inspectId: string | undefined;
  const generationOrigins = new Map<
    string,
    { catalogId: string; createKey?: string; draft?: { key: string; text: string } }
  >();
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
  let reading: { taskId: string; count: number; history?: TranscriptState } | undefined;
  let manualReconnect = false;
  let expiredTaskId: string | null = null;
  let view: AgentSessionView = {
    ...initial,
    machines: [],
    setDraft,
    setModelChoice: () => {},
    holdLiveMessage,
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
    if (changes.selection || "catalog" in changes) {
      const { selection, catalog } = view;
      const key = targetKey(selection);
      const { signal } = current;
      const session = catalog?.sessions.find(
        (s) => s.workspaceId === selection.workspaceId && s.sessionId === selection.sessionId,
      );
      const protocol = selectedMachine(view.machines, selection).machine?.protocolVersion;
      const model = resolveModel(
        catalog ?? {},
        session,
        catalog ? choices.get(key) : undefined,
        protocol,
      );
      view = {
        ...view,
        ...model,
        setModelChoice(choice) {
          if (
            !notify ||
            signal.aborted ||
            version !== getSessionVersion() ||
            catalog !== view.catalog ||
            key !== targetKey(view.selection) ||
            !canCompose(view)
          )
            return;
          if (!catalog?.modelSelection && !(choice.followNative && model.modelChoice)) return;
          const next = resolveModel(catalog ?? {}, session, choice, protocol);
          if (next.modelIssue) return;
          choices.set(key, choice);
          update(next);
        },
      };
    }
    notify?.();
  }

  function remember() {
    if (version === getSessionVersion()) saveSelection(userId, view.selection, pending);
  }

  function matchesCatalog({ machineId, harness }: Pick<AgentSelection, "machineId" | "harness">) {
    return machineId === view.selection.machineId && harness === view.selection.harness;
  }

  function setRowIssue(
    target: AgentTarget,
    cause?: AgentTaskReason | "inspect" | "verifying",
    sourceCatalogId = view.catalog?.catalogId,
  ) {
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
        ? sourceCatalogId
        : undefined;
    const old = view.rowIssues?.get(key);
    if (old?.reason === reason && old?.catalogId === catalogId) return;
    const rowIssues = new Map(view.rowIssues);
    const { machineId, harness } = target;
    if (reason) rowIssues.set(key, { machineId, harness, reason, catalogId });
    else rowIssues.delete(key);
    update({ rowIssues });
  }

  function otherRow(input: Pending) {
    if (!input.action || input.action === "history") return;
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
    // 即使用户又清空了下一条，也不应恢复旧提问。
    for (const origin of generationOrigins.values()) {
      if (origin.draft?.key === key) delete origin.draft;
      if (origin.createKey === key) delete origin.createKey;
    }
    if (text) drafts.set(key, text);
    else drafts.delete(key);
    update({ draft: text });
  }

  function holdLiveMessage(messageId: number) {
    const { transcript, selection } = view;
    if (
      !transcript ||
      transcript.taskId !== selection.taskId ||
      messageId < transcript.ids.next ||
      messageId >= transcript.ids.next + transcript.assistants.length
    )
      return;
    const active = (reading ??= { taskId: transcript.taskId, count: 0 });
    active.count++;
    return () => {
      if (reading !== active || --active.count > 0) return;
      reading = undefined;
      if (active.history && active.taskId === view.transcript?.taskId)
        update({ transcript: active.history });
    };
  }

  function nextTranscript(task: AgentTaskInput | AgentTaskSummary) {
    // 详情展开只延后展示；新轮次建窗时应继承已回读的原生历史，而不是查询前的旧画面。
    const { transcript } = view;
    const prior =
      task.action === "send" && reading?.history && reading.taskId === transcript?.taskId
        ? reading.history
        : transcript;
    return createTranscript(task, prior);
  }

  function resetReader(freeze = false) {
    // 离线保留可见窗口和展开状态，但同版目录也不能证明暂存的历史仍然最新。
    if (!freeze) reading = undefined;
    else if (reading) delete reading.history;
    // 失败的回读仍需手动重试。
    if (!freeze || following || historyRequest === "requested") historyRequest = "idle";
    current.abort();
    metadata?.abort();
    submissions.clear();
    inspectId = undefined;
    resume = undefined;
    following = false;
    reader = undefined;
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
      catalogStatus: sameCatalog ? view.catalogStatus : "idle",
      draft: drafts.get(targetKey(selection)) ?? "",
    });
    remember();
    void refresh();
  }

  function bind(selection: AgentSelection, transferDraft = true) {
    const previous = targetKey(view.selection);
    const key = targetKey(selection);
    if (previous !== key) {
      drafts.delete(previous);
      if (transferDraft && view.draft) drafts.set(key, view.draft);
      const choice = choices.get(previous);
      choices.delete(previous);
      if (transferDraft && choice) choices.set(key, choice);
    }
    update({ selection, draft: transferDraft ? view.draft : (drafts.get(key) ?? "") });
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
    // 同一份快照也会确认已切走的会话；仅释放目标和设置都吻合的草稿。
    for (const session of catalog.sessions) {
      if (!choices.size) break;
      const { workspaceId, sessionId } = session;
      const key = targetKey({ ...view.selection, workspaceId, sessionId });
      const draft = choices.get(key);
      if (
        draft &&
        draft.modelKey === session.modelKey &&
        draft.effort === session.effort &&
        draft.followNative === session.followNative &&
        !resolveModel(catalog, session).modelIssue
      )
        choices.delete(key);
    }
    update({ catalog, catalogStatus: "ready", rowIssues, reason });
  }

  async function refreshMachines(signal: AbortSignal) {
    for (let attempt = 0; ; attempt++) {
      const machines = await api.listAgentMachines(signal);
      signal.throwIfAborted();
      const { machine, harness } = selectedMachine(machines, view.selection);
      if (view.selection.machineId && !machine?.online) {
        // 保留已交付的窗口和展开状态；取消所有读者/查证，旧回调不得在重连后写入。
        resetReader(true);
        current = new AbortController();
        update({ machines, status: "offline", busy: false, catalogStatus: "idle" });
        return;
      }
      if (!machine || !harness?.catalogId || !harness.parts) {
        update({ machines, catalog: null, catalogStatus: "idle" });
        return;
      }
      if (
        view.catalogStatus === "ready" &&
        harness.catalogId === view.catalog?.catalogId &&
        machine.protocolVersion ===
          selectedMachine(view.machines, view.selection).machine?.protocolVersion
      ) {
        update({ machines, catalogStatus: "ready" });
        return;
      }
      update({
        machines,
        catalogStatus: "loading",
        busy: view.busy || view.catalogStatus !== "ready",
      });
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
      if (signal.aborted) return;
      if (input.action !== "create") setRowIssue(input, pendingReason(error));
      if (errorCode(error) === BusinessErrorCode.ResourceLocked) await afterAction();
    }
  }

  function pendingHere(id: string): Pending | undefined {
    const input = pending.get(id);
    if (!input) return;
    if (input.machineId) return input.machineId === view.selection.machineId ? input : undefined;
    // 旧版只保存 ID。活动摘要能证明归属，否则有离线设备时不能试探性读取任务。
    const active = view.machines.find(
      (m) => m.online && m.activeTasks.some((t) => t.taskId === id && t.machineId === m.machineId),
    );
    if (!active) return view.machines.every((m) => m.online) ? input : undefined;
    const known = { machineId: active.machineId };
    pending.set(id, known);
    remember();
    return active.machineId === view.selection.machineId ? known : undefined;
  }

  async function verifyPending(signal: AbortSignal) {
    let verified: AgentTaskSummary | undefined;
    let history: { task: AgentTaskSummary; input: AgentTaskInput } | undefined;
    const posting = new Set(Array.from(submissions.values(), (s) => s.taskId));
    // 只有仍可核实的人工确认才能独占刷新。旧 ID 留在 pending，不再占用当前设备。
    if (inspectId && !pendingHere(inspectId)) inspectId = undefined;
    const inspecting = inspectId;
    for (const id of [...pending.keys()]) {
      if (posting.has(id) || (inspecting && id !== inspecting)) continue;
      const input = pendingHere(id);
      if (!input) continue;
      const other = otherRow(input);
      if (other) {
        void verifyOtherRow(other, signal);
        continue;
      }
      if (following) continue;
      let task = await queryPending(id, signal);
      signal.throwIfAborted();
      if (input.machineId && input.machineId !== task.machineId)
        throw new Error("Agent task target changed");
      if (input.action) checkReceipt(input, task);
      const selected = matchesTask(view.selection, task);
      if (!input.action && isRunning(task)) {
        const { machineId, harness, workspaceId, sessionId, action } = task;
        if (sessionId && (action === "rename" || action === "archive")) {
          const operation = { machineId, harness, workspaceId, sessionId, action, taskId: id };
          pending.set(id, operation);
          remember();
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
      if ("text" in input) acceptGeneration(input);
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
      await refreshMachines(read);
      read.throwIfAborted();
      if (view.catalogStatus !== "ready") {
        // 新启动的设备可能已在线但尚未发布目录，不能提前解除恢复锁。
        if (!following && view.selection.workspaceId && view.catalogStatus === "idle")
          update({ status: "loading", busy: true });
        else if (!following) ready();
        return;
      }
      const checked = pending.size ? await verifyPending(read) : undefined;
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
      if (
        selection.sessionId &&
        !view.catalog?.sessions.some(
          (s) => s.workspaceId === selection.workspaceId && s.sessionId === selection.sessionId,
        ) &&
        !machine?.activeTasks.some((t) => matchesTask(selection, t))
      ) {
        ready();
        return;
      }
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
      let input = historyInput();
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
          const state = after && transcript ? transcript : nextTranscript(task);
          void follow(task, state, signal).catch((error) => failed(signal, error));
          return;
        }
        if (isRunning(task)) {
          update({ status: "waiting", busy: true });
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
        // 最新生成已过回放期，之前完成的自动回读不应阻止本次重新定位。
        input ??= historyInput();
      }
      if (
        input &&
        !readOnly &&
        (decision.kind === "history" ||
          decision.kind === "subscribe" ||
          decision.kind === "readonly")
      ) {
        void startHistory(input, signal);
      } else ready();
    } catch (error) {
      if (read.aborted) return;
      if (errorCode(error) === BusinessErrorCode.ResourceLocked) {
        await afterAction();
        if (signal.aborted) return;
      } else update({ catalogStatus: "error" });
      if (!following) failed(signal, error);
    }
  }

  function failed(signal: AbortSignal, error: unknown, submittedId?: string) {
    if (signal.aborted) return;
    following = false;
    if (
      submittedId
        ? pending.has(submittedId)
        : (inspectId && pending.has(inspectId)) ||
          [...pending.values()].some(
            (input) => input.machineId === view.selection.machineId && !otherRow(input),
          )
    ) {
      const id = submittedId && submittedId !== inspectId ? undefined : inspectId;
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
    if (input?.action && input.action !== "create" && input.action !== "history")
      setRowIssue(input);
    if (input?.action === "create" || input?.action === "send")
      generationOrigins.delete(generationKey(input));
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
      if (reading?.taskId !== next.taskId) reading = undefined;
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
        // EOF 也可能是离线导致的正常断流，先核对在线状态再读取原任务。
        if (!pause) {
          const synced = await afterAction();
          signal.throwIfAborted();
          if (!synced || view.catalogStatus !== "ready")
            throw new Error("Agent catalog unavailable");
        }
      },
    });
    signal.throwIfAborted();
    let reason = result.reason;
    if (generation) {
      const key = generationKey(task);
      const { catalogId, createKey, draft } = generationOrigins.get(key) ?? {};
      generationOrigins.delete(key);
      publish(result, task);
      const target = asTarget(view.selection);
      // 首帧即拒绝才证明没有执行；已绑定或已经开始的任务不能当成新草稿。
      if (reason === "target_changed" && result.lastAppliedSeq === 1) {
        // 新建任务的临时行和目录草稿是两个目标。用户另写、清空或重选后只解除绑定。
        const fresh =
          task.action === "create" && !target ? { ...view.selection, taskId: null } : null;
        const restore = !fresh || (createKey === targetKey(fresh) && !choices.has(createKey));
        if (restore && draft?.key === targetKey(view.selection) && !view.draft)
          setDraft(draft.text);
        if (fresh) bind(fresh, restore);
      }
      if (target && reason === "target_changed") {
        // 回放只证明本轮失败；没有本页提交证据，不能把当前清单当作失败的来源。
        if (!catalogId || (view.catalog && catalogId !== view.catalog.catalogId)) reason = null;
        else setRowIssue(target, reason, catalogId);
      }
    }
    if (history && !result.reason) {
      const target = asTarget(view.selection);
      if (target) setRowIssue(target);
      // 仍正常回读，但实时 ID 与原生 ID 不可互推。读者收起后再整页替换。
      const reason = targetChanged(view) ? null : view.reason;
      if (reading && reading.taskId === view.transcript?.taskId) {
        reading.history = result;
        update({ reason });
      } else update({ transcript: result, reason });
    }
    if (generation || (reason && !view.reason)) update({ reason });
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
    if (generation) {
      // 离开目标时保留尚未收到终态的提交来源；长期不再打开的任务按提交顺序淘汰。
      const submitted = { ...previous, taskId: input.taskId };
      if (view.catalog) {
        generationOrigins.set(generationKey(input), {
          catalogId: view.catalog.catalogId,
          createKey: input.action === "create" ? targetKey(previous) : undefined,
          draft: { key: targetKey(submitted), text: input.text },
        });
        if (generationOrigins.size > maxGenerationOrigins)
          generationOrigins.delete(generationOrigins.keys().next().value!);
      }
      bind(submitted);
    } else remember();
    let task: AgentTaskSummary;
    try {
      task = await api.submitAgentTask(input, signal);
    } catch (error) {
      signal.throwIfAborted();
      if (version !== getSessionVersion()) throw error;
      const code = errorCode(error);
      if (code && code !== BusinessErrorCode.Internal) {
        pending.delete(input.taskId);
        if (generation) {
          generationOrigins.delete(generationKey(input));
          bind(previous);
        } else remember();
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
      const key = targetKey({ ...target, taskId: null });
      drafts.delete(key);
      choices.delete(key);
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
        const result = await follow(task, nextTranscript(input), signal);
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
        operation.action &&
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
      for (const [taskId, machineId] of saved.pending) pending.set(taskId, { machineId });
      restored = true;
    }
    update({ ...initial, selection, machines: [], draft: drafts.get(targetKey(selection)) ?? "" });
    const key = agentSelectionKey(userId);
    const logout = () => {
      resetReader();
      restored = false;
      drafts.clear();
      choices.clear();
      generationOrigins.clear();
      pending.clear();
      update({ ...initial, machines: [] });
      notify = undefined;
    };
    const onStorage = (event: StorageEvent) => {
      if ((event.key === key || event.key === null) && event.newValue === null) logout();
      else if (isTokenChange(event) && version !== getSessionVersion()) {
        // 先中止旧读写。身份复核后同一账号重订阅可继续使用内存草稿。
        resetReader();
        generationOrigins.clear();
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
