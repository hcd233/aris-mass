"use client";

import { useCallback, useMemo, useSyncExternalStore } from "react";
import { useAutoRefresh } from "@/hooks/use-auto-refresh";
import { agentSelectionKey } from "@/lib/agent-selection";
import { api } from "@/lib/api-client";
import { BusinessErrorCode, parseError } from "@/lib/api-errors";
import { getSessionVersion, isTokenChange } from "@/lib/token-store";
import type {
  AgentMachine,
  AgentModelChoice,
  AgentSelection,
  AgentSession,
  AgentTarget,
  AgentTaskInput,
  AgentTaskReason,
  AgentTaskSummary,
} from "@/lib/types";
import {
  canCompose,
  loadCatalog,
  selectedMachine,
  targetChanged,
  type AgentCatalog,
} from "./catalog";
import { resolveModel, type ModelState } from "./model-selection";
import {
  checkReceipt,
  createPendingOperations,
  pendingReason,
  waitForShortTask,
  type Management,
  type PendingInput,
} from "./pending-operations";
import { errorCode, isGeneration, isRunning, matchesTask, waitForRetry } from "./recovery";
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
  traceId?: string;
  reason: "target_changed" | "history_changed" | "verifying" | "inspect";
  catalogId?: string;
  archive?: { workspaceId: string; sessionId: string; taskId: string; acknowledge(): void };
}

const maxGenerationOrigins = 64;

function generationKey(task: AgentTaskInput | AgentTaskSummary) {
  // create 提交时还未绑定会话，重放时仍按创建任务定位。
  const sessionId = task.action === "create" ? null : task.sessionId;
  return JSON.stringify([task.machineId, task.harness, task.workspaceId, sessionId, task.taskId]);
}

function confirmsChoice(catalog: AgentCatalog, session: AgentSession, choice: AgentModelChoice) {
  return (
    choice.modelKey === session.modelKey &&
    choice.effort === session.effort &&
    choice.followNative === session.followNative &&
    !resolveModel(catalog, session).modelIssue
  );
}

export interface AgentSessionView extends ModelState {
  rowIssues?: ReadonlyMap<string, RowIssue>;
  requestTraceId?: string;
  catalogTraceId?: string;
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
  recoverDraft?: () => void;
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
  const drafts = createSessionDrafts((target, choice) => {
    if (!target.sessionId || !matchesCatalog(target) || view.catalogStatus !== "ready")
      return false;
    const session = catalogSession(target);
    return !!view.catalog && !!session && confirmsChoice(view.catalog, session, choice);
  });
  const { choices, recoverable } = drafts;
  const generationOrigins = new Map<
    string,
    {
      catalogId: string;
      createKey?: string;
      createChoice?: AgentModelChoice;
      draft?: { key: string; text: string };
    }
  >();
  const pending = createPendingOperations(userId, {
    isCurrent: () => !!notify && version === getSessionVersion(),
    issue: (target, reason, error) =>
      setRowIssue(target, reason, undefined, parseError(error).traceId),
    resolved: resolvePending,
    refreshMachines: afterAction,
  });
  let reader = new SessionReader();
  let notify: (() => void) | undefined;
  let version: number | null = null;
  let restored = false;
  let reading: { taskId: string; count: number; history?: TranscriptState } | undefined;
  let view: AgentSessionView = {
    ...initial,
    machines: [],
    setDraft: () => {},
    setModelChoice: () => {},
    holdLiveMessage,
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

  function catalogSession(selection: AgentSelection, catalog = view.catalog) {
    return catalog?.sessions.find(
      (s) => s.workspaceId === selection.workspaceId && s.sessionId === selection.sessionId,
    );
  }

  let frame: number | undefined;
  let deadline: ReturnType<typeof setTimeout> | undefined;
  function cancelFrame() {
    if (frame === undefined) return;
    cancelAnimationFrame(frame);
    clearTimeout(deadline);
    frame = undefined;
  }
  function flush() {
    cancelFrame();
    notify?.();
  }

  function update(changes: Partial<AgentSessionView>, streaming = false) {
    view = { ...view, ...changes };
    if (changes.status || changes.selection) view.requestTraceId = changes.requestTraceId;
    if (changes.catalogStatus) view.catalogTraceId = changes.catalogTraceId;
    // 重连加载目录时已允许输入，草稿回调不能继续使用离线前的读者。
    if (changes.selection || "catalog" in changes || changes.catalogStatus === "loading") {
      const { selection, catalog } = view;
      const key = targetKey(selection);
      const { signal } = reader;
      const session = catalogSession(selection);
      const protocol = selectedMachine(view.machines, selection).machine?.protocolVersion;
      const model = resolveModel(
        catalog ?? {},
        session,
        catalog ? choices.get(key) : undefined,
        protocol,
      );
      const currentTarget = () =>
        !!notify &&
        !signal.aborted &&
        version === getSessionVersion() &&
        key === targetKey(view.selection);
      view = {
        ...view,
        ...model,
        recoverDraft: recoverable.has(key)
          ? () => {
              const text = recoverable.get(key);
              if (currentTarget() && !view.draft && text) writeDraft(text);
            }
          : undefined,
        setDraft(text) {
          if (currentTarget()) writeDraft(text);
        },
        setModelChoice(choice) {
          if (!currentTarget() || catalog !== view.catalog || !canCompose(view)) return;
          if (!catalog?.modelSelection && !(choice.followNative && model.modelChoice)) return;
          const next = resolveModel(catalog ?? {}, session, choice, protocol);
          if (next.modelIssue) return;
          // 每次改选都是一份新草稿，即使用户再次点选相同模型和档位。
          choices.set(key, { ...choice });
          update(next);
        },
      };
    }
    // 状态和续读序号立即可见，只合并连续正文的渲染通知。后台标签页也有定时兜底。
    if (streaming && typeof requestAnimationFrame === "function") {
      if (frame === undefined) {
        frame = requestAnimationFrame(flush);
        deadline = setTimeout(flush, 50);
      }
    } else flush();
  }

  function remember() {
    if (version === getSessionVersion()) saveSelection(userId, view.selection);
  }

  function matchesCatalog({ machineId, harness }: Pick<AgentSelection, "machineId" | "harness">) {
    return machineId === view.selection.machineId && harness === view.selection.harness;
  }

  function setRowIssue(
    target: AgentTarget | Management,
    cause?: AgentTaskReason | "inspect" | "verifying",
    sourceCatalogId = matchesCatalog(target) ? view.catalog?.catalogId : undefined,
    traceId?: string,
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
      reason === "target_changed" || reason === "history_changed" ? sourceCatalogId : undefined;
    const taskId =
      reason === "inspect" && "action" in target && target.action === "archive"
        ? target.taskId
        : undefined;
    const old = view.rowIssues?.get(key);
    if (
      old?.reason === reason &&
      old?.catalogId === catalogId &&
      old?.traceId === traceId &&
      old?.archive?.taskId === taskId
    )
      return;
    const rowIssues = new Map(view.rowIssues);
    const { machineId, harness, workspaceId, sessionId } = target;
    const archive = taskId
      ? {
          workspaceId,
          sessionId,
          taskId,
          acknowledge() {
            if (
              !notify ||
              version !== getSessionVersion() ||
              view.catalogStatus !== "ready" ||
              !matchesCatalog(target) ||
              sameTarget(view.selection, target) ||
              view.rowIssues?.get(key)?.archive !== archive
            )
              return;
            pending.complete(taskId);
            setRowIssue(target);
          },
        }
      : undefined;
    if (reason) rowIssues.set(key, { machineId, harness, reason, catalogId, traceId, archive });
    else rowIssues.delete(key);
    update({ rowIssues });
  }

  function confirmCreation(task: AgentTaskSummary, sessionId = task.sessionId) {
    if (task.action !== "create" || !sessionId) return;
    const origin = generationOrigins.get(generationKey(task));
    // 原清单尚未同步时继续显示本轮选择。成功后新版清单可能已经包含另一端的下一轮。
    if (
      !origin?.createChoice ||
      (matchesCatalog(task) && view.catalog?.catalogId === origin.catalogId)
    )
      return;
    const source = targetKey({ ...task, sessionId: null });
    const bound = targetKey({ ...task, sessionId });
    if (choices.get(source) === origin.createChoice) choices.delete(source);
    if (choices.get(bound) !== origin.createChoice) return;
    choices.delete(bound);
    if (bound === targetKey(view.selection)) update({ selection: view.selection });
  }

  function observeCreation(task: AgentTaskSummary) {
    // 当前任务等 bound 再迁移，仍在等回执的任务先核对原稿是否已受理。
    if (task.taskId !== view.selection.taskId && !pending.has(task.taskId)) drafts.observe(task);
  }

  function applyTaskIssue(
    target: AgentTarget,
    task: AgentTaskSummary,
    reason: AgentTaskReason | null,
  ) {
    if (reason === "target_changed" && isGeneration(task)) {
      // 回放只证明本轮失败；目录暂缺时仍须沿用实际提交版本，不能锁住下一版。
      const catalogId = generationOrigins.get(generationKey(task))?.catalogId;
      if (
        !catalogId ||
        (matchesCatalog(target) && view.catalog && catalogId !== view.catalog.catalogId)
      )
        return null;
      setRowIssue(target, reason, catalogId);
    } else if (reason === "history_changed" || reason === "target_changed") {
      setRowIssue(target, reason);
    }
    return reason;
  }

  function resolvePending(task: AgentTaskSummary, input?: PendingInput) {
    if (input && "text" in input) acceptGeneration(input, task.sessionId);
    if (task.state === "succeeded") confirmCreation(task);
    observeCreation(task);
    if (!task.sessionId) return;
    const target = { ...task, sessionId: task.sessionId };
    if (task.action !== "rename" && task.action !== "archive") {
      applyTaskIssue(target, task, task.reason ?? null);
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

  function writeDraft(text: string) {
    if (!view.selection.workspaceId) return;
    const key = targetKey(view.selection);
    // bound 后原稿仍按创建任务定位。正式会话中另写再清空，也要取消取回原稿。
    const creating =
      view.selection.sessionId && view.selection.taskId
        ? targetKey({ ...view.selection, sessionId: null })
        : null;
    for (const origin of generationOrigins.values()) {
      if (origin.draft?.key === key || origin.draft?.key === creating) delete origin.draft;
      if (origin.createKey === key) delete origin.createKey;
    }
    drafts.set(view.selection, text);
    update({ draft: text, recoverDraft: undefined });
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
    cancelFrame();
    reader.abort();
    pending.reset();
    if (freeze) {
      // 已完成的回读在重新上线时重取；失败的回读仍需手动重试。
      const failed = !reader.following && reader.historyRequest === "failed";
      reader = new SessionReader();
      if (failed) reader.historyRequest = "failed";
    }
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
      catalogStatus: sameCatalog ? view.catalogStatus : "idle",
      draft: drafts.select(selection),
    });
    remember();
    void refresh();
  }

  function bind(selection: AgentSelection, transferDraft = true) {
    if (!transferDraft) drafts.discard(view.selection);
    update({ selection, draft: drafts.select(selection, view.selection) });
    remember();
  }

  function publishCatalog(catalog: AgentCatalog) {
    // 目录还会因其他会话变化而换版。只让当前目标的旧窗口失效，失败仍需手动重试。
    if (
      reader.historyRequest === "requested" &&
      catalogSession(view.selection, catalog)?.updatedAt !==
        catalogSession(view.selection)?.updatedAt
    ) {
      reader.historyRequest = "idle";
      if (reading) delete reading.history;
    }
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
      if (draft && confirmsChoice(catalog, session, draft)) choices.delete(key);
    }
    update({ catalog, catalogStatus: "ready", rowIssues, reason });
  }

  async function refreshMachines(signal: AbortSignal) {
    for (let attempt = 0; ; attempt++) {
      const machines = await api.listAgentMachines(signal);
      signal.throwIfAborted();
      for (const machine of machines) {
        if (machine.online) machine.activeTasks.forEach(observeCreation);
      }
      const { machine, harness } = selectedMachine(machines, view.selection);
      if (view.selection.machineId && !machine?.online) {
        // 保留已交付的窗口和展开状态；取消所有读者/查证，旧回调不得在重连后写入。
        resetReader(true);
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
        update({ catalogStatus: "error", catalogTraceId: parseError(error).traceId });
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
    } catch (error) {
      if (!read.aborted)
        update({ catalogStatus: "error", catalogTraceId: parseError(error).traceId });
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
      await refreshMachines(read);
      read.throwIfAborted();
      if (view.catalogStatus !== "ready") {
        // 新启动的设备可能已在线但尚未发布目录，不能提前解除恢复锁。
        if (!reader.following && view.selection.workspaceId && view.catalogStatus === "idle")
          update({ status: "loading", busy: true });
        else if (!reader.following) ready();
        return;
      }
      const checked = pending.size ? await pending.verify(view, reader.following, read) : undefined;
      read.throwIfAborted();
      if (checked?.resetHistory) reader.historyRequest = "idle";
      if (await reader.checkActive(read)) return;
      read.throwIfAborted();
      if (reader.following || signal.aborted) return;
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
        const { task, input, updatedAt } = checked.history;
        pending.complete(task.taskId);
        // 回执只证明旧任务已受理，不能让旧版本的读取重新占用当前窗口。
        if (updatedAt !== catalogSession(selection)?.updatedAt) reader.historyRequest = "idle";
        else if (!machine?.activeTasks.some((t) => isGeneration(t) && matchesTask(selection, t))) {
          const state = createTranscript(input, transcript);
          reader.start(task.action, readOnly);
          void follow(task, state, signal).catch((error) => failed(signal, error));
          return;
        }
      }
      let input = reader.historyInput(view);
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
        reader.historyRequest = "idle";
        // 最新生成已过回放期，之前完成的自动回读不应阻止本次重新定位。
        input ??= reader.historyInput(view);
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
      } else update({ catalogStatus: "error", catalogTraceId: parseError(error).traceId });
      if (!reader.following) failed(signal, error);
    }
  }

  function failed(signal: AbortSignal, error: unknown, submittedId?: string) {
    if (signal.aborted) return;
    reader.following = false;
    if (submittedId ? pending.has(submittedId) : pending.hasCurrent(view.selection)) {
      const id = submittedId && submittedId !== pending.inspectId ? undefined : pending.inspectId;
      update({
        status: id && pending.has(id) ? "inspect" : "verifying",
        requestTraceId: parseError(error).traceId,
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
      update({ status: "error", busy: false, requestTraceId: parseError(error).traceId });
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
    if (input?.action === "create" || input?.action === "send")
      generationOrigins.delete(generationKey(input));
    if (id === view.selection.taskId) bind({ ...view.selection, taskId: null });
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
      const prior = view.transcript;
      const streaming =
        !next.terminal &&
        prior?.taskId === next.taskId &&
        prior.assistants.length > 0 &&
        next.assistants !== prior.assistants;
      update({ transcript: next, task: summary }, streaming);
    }
    if (task.state === "succeeded") confirmCreation(task);
    publish(state, task);
    update({
      busy: true,
      status: history ? "history" : task.state === "queued" ? "queued" : "following",
    });
    const result = await reader.read(
      task,
      state,
      publish,
      (status, requestTraceId) => {
        if (view.status !== status || view.requestTraceId !== requestTraceId)
          update({ status, requestTraceId });
      },
      async () => ({
        ready: (await afterAction()) && view.catalogStatus === "ready",
        traceId: view.catalogStatus === "error" ? view.catalogTraceId : undefined,
      }),
    );
    signal.throwIfAborted();
    if (history && reader.historyRequest === "idle") {
      // 回读期间目标已更新，不能发布旧页，也不能绕过 latest 直接提交下一次回读。
      reader.following = false;
      void refresh(reader.manualReconnect);
      // 旧流的失败也已失效，不能再由 execute 将新窗口标记为 failed。
      return state;
    }
    if (!result.reason && result.target.sessionId) confirmCreation(task, result.target.sessionId);
    if (generation) publish(result, task);
    const target = asTarget(view.selection);
    const reason = target ? applyTaskIssue(target, task, result.reason) : result.reason;
    if (generation) {
      const key = generationKey(task);
      const { createKey, draft } = generationOrigins.get(key) ?? {};
      generationOrigins.delete(key);
      // 首帧即拒绝才证明没有执行；已绑定或已经开始的任务不能当成新草稿。
      if (result.reason === "target_changed" && result.lastAppliedSeq === 1) {
        // 新建任务的临时行和目录草稿是两个目标。用户另写、清空或重选后只解除绑定。
        const fresh =
          task.action === "create" && !target ? { ...view.selection, taskId: null } : null;
        const restore = !fresh || (createKey === targetKey(fresh) && !choices.has(createKey));
        if (restore && draft?.key === targetKey(view.selection) && !view.draft)
          writeDraft(draft.text);
        if (fresh) bind(fresh, restore);
      } else if (result.reason === "target_changed" && draft && !view.draft) {
        // 历史和用户回显都不能证明已经投递。原生回读会替换窗口，只提供手动取回。
        const key = targetKey(view.selection);
        if (draft.key === key || (task.action === "create" && target)) {
          recoverable.set(key, draft.text);
          update({ selection: view.selection });
        }
      }
    }
    if (history && result.reason && !result.prepend) reader.historyRequest = "failed";
    if (history && !result.reason) {
      if (target && !result.prepend) setRowIssue(target);
      // 仍正常回读，但实时 ID 与原生 ID 不可互推。读者收起后再整页替换。
      const reason = !view.transcript || targetChanged(view) ? null : view.reason;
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
    pending.record(
      input,
      input.action === "history" ? catalogSession(previous)?.updatedAt : undefined,
    );
    if (generation) {
      // 离开目标时保留尚未收到终态的提交来源；长期不再打开的任务按提交顺序淘汰。
      const submitted = { ...previous, taskId: input.taskId };
      if (view.catalog) {
        const createKey = input.action === "create" ? targetKey(previous) : undefined;
        generationOrigins.set(generationKey(input), {
          catalogId: view.catalog.catalogId,
          createKey,
          createChoice: createKey ? choices.get(createKey) : undefined,
          draft: { key: targetKey(submitted), text: input.text },
        });
        if (generationOrigins.size > maxGenerationOrigins)
          generationOrigins.delete(generationOrigins.keys().next().value!);
      }
      bind(submitted);
    }
    let task: AgentTaskSummary;
    try {
      task = await api.submitAgentTask(input, signal);
    } catch (error) {
      signal.throwIfAborted();
      if (version !== getSessionVersion()) throw error;
      const code = errorCode(error);
      if (code && code !== BusinessErrorCode.Internal) {
        pending.complete(input.taskId);
        if (generation) {
          generationOrigins.delete(generationKey(input));
          bind(previous);
        }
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
      drafts.discard({ ...target, taskId: null });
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
        const result = await follow(task, nextTranscript(input), signal);
        if (result.reason) throw new Error(result.reason);
      }
    } catch (error) {
      if (!signal.aborted) {
        if (input.action === "history" && input.before === undefined && !pending.has(input.taskId))
          reader.historyRequest = "failed";
        if (selected) failed(signal, error, input.taskId);
        else if (row && pending.has(input.taskId))
          setRowIssue(input, pendingReason(error), undefined, parseError(error).traceId);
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
      pending.restore(saved.pending);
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
      generationOrigins.clear();
      pending.restore();
      update({ ...initial, machines: [] });
      notify = undefined;
    };
    const onStorage = (event: StorageEvent) => {
      if ((event.key === key || event.key === null) && event.newValue === null) logout();
      else if (isTokenChange(event) && version !== getSessionVersion()) {
        // 先中止旧读写。身份复核后同一账号重订阅可继续使用内存草稿。
        resetReader();
        generationOrigins.clear();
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
