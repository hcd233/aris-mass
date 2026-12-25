import { api, ApiError } from "@/lib/api-client";
import { BusinessErrorCode } from "@/lib/api-errors";
import type {
  AgentAction,
  AgentCatalogPage,
  AgentHarness,
  AgentHarnessSummary,
  AgentMachine,
  AgentSelection,
  AgentSession,
  AgentTaskInput,
  AgentTaskSummary,
  AgentWorkspace,
} from "@/lib/types";
import { isGeneration, isRunning } from "./recovery";
import { emptySelection, sameTarget, targetKey } from "./selection";
import type { AgentSessionView } from "./use-agent-session";

export type AgentCatalog = Omit<AgentCatalogPage, "part" | "parts">;

export function selectedMachine(machines: AgentMachine[], selection: AgentSelection) {
  const machine = machines.find((m) => m.machineId === selection.machineId);
  const harness = machine?.harnesses.find((h) => h.harness === selection.harness);
  return { machine, harness };
}

/** 所有页都通过同一快照校验后才发布。 */
export async function loadCatalog(
  machineId: string,
  summary: AgentHarnessSummary,
  signal: AbortSignal,
): Promise<AgentCatalog> {
  const { harness, catalogId, parts } = summary;
  const catalog: AgentCatalog = { catalogId, workspaces: [], sessions: [] };
  const keys = new Set<string>();
  for (let part = 0; part < parts; part++) {
    const page = await api.getAgentCatalog({ machineId, harness, catalogId, part }, signal);
    signal.throwIfAborted();
    if (page.catalogId !== catalogId || page.part !== part || page.parts !== parts) {
      throw new ApiError(
        200,
        JSON.stringify({ error: { code: BusinessErrorCode.ResourceLocked } }),
      );
    }
    if (part === 0 && page.modelSelection) {
      catalog.modelSelection = true;
      catalog.models = [];
    }
    if (!!page.modelSelection !== !!catalog.modelSelection)
      throw new Error("Inconsistent model selection");
    for (const model of page.models ?? []) {
      if (!catalog.models || keys.has(model.key)) throw new Error("Invalid agent model catalog");
      keys.add(model.key);
      catalog.models.push(model);
    }
    catalog.workspaces.push(...page.workspaces);
    catalog.sessions.push(...page.sessions);
  }
  return catalog;
}

function readyMachine(view: AgentSessionView, action: AgentAction) {
  const { machine, harness } = selectedMachine(view.machines, view.selection);
  return machine?.online &&
    harness?.status === "ready" &&
    view.catalogStatus === "ready" &&
    view.catalog?.catalogId === harness.catalogId &&
    harness.capabilities?.includes(action)
    ? machine
    : undefined;
}

export function targetChanged({ reason }: AgentSessionView) {
  return reason === "target_changed" || reason === "history_changed";
}

export function rowIssue(view: AgentSessionView, target: AgentSelection) {
  return view.rowIssues?.get(targetKey(target))?.reason;
}

/** 设置尚未确认时仍能编辑草稿、修正模型，但不能提交。 */
export function canCompose(view: AgentSessionView) {
  const { selection } = view;
  return canSubmit(
    { ...view, modelIssue: undefined },
    { ...selection, action: selection.sessionId ? "send" : "create" },
  );
}

// 渲染时只需目标和动作。用户确认后再创建 taskId 和请求正文。
export function canSubmit(
  view: AgentSessionView,
  input: AgentTaskInput | (AgentSelection & { action: AgentAction; before?: string }),
): boolean {
  const machine = readyMachine(view, input.action);
  const { catalog, selection } = view;
  if (
    !machine ||
    !catalog ||
    input.machineId !== machine.machineId ||
    input.harness !== selection.harness
  )
    return false;

  if (input.action === "create" || input.action === "send") {
    if (view.modelIssue || (catalog.modelSelection && !catalog.models?.length)) return false;
    // 提交时再核对一次，避免已打开的控件用过期选择、或省略设置绕过确认。
    if (
      "text" in input &&
      (input.modelKey !== view.modelChoice?.modelKey ||
        input.effort !== view.modelChoice?.effort ||
        input.followNative !== view.modelChoice?.followNative)
    )
      return false;
  }
  const workspace = catalog.workspaces.find((w) => w.workspaceId === input.workspaceId);
  if (!workspace) return false;
  if (input.action === "create") {
    return (
      workspace.available &&
      selection.workspaceId === input.workspaceId &&
      !selection.sessionId &&
      !selection.taskId &&
      !view.busy
    );
  }
  const current = sameTarget(selection, input);
  const issue = rowIssue(view, input);
  if ((current && view.busy) || issue === "verifying" || issue === "inspect") return false;
  if (
    (issue || (current && targetChanged(view))) &&
    (input.action !== "history" || input.before !== undefined)
  )
    return false;
  if ((input.action === "send" || input.action === "history") && !current) return false;
  if (
    input.action === "history" &&
    input.before !== undefined &&
    (input.before !== view.transcript?.before || view.transcript.taskId === selection.taskId)
  )
    return false;
  if (
    machine.activeTasks.some(
      (t) =>
        t.harness === input.harness &&
        t.workspaceId === input.workspaceId &&
        t.sessionId === input.sessionId,
    )
  )
    return false;
  const session = catalog.sessions.find(
    (s) => s.workspaceId === input.workspaceId && s.sessionId === input.sessionId,
  );
  if (!session?.capabilities?.includes(input.action)) return false;
  return input.action === "history" || (workspace.available && !session.busy);
}

export function scopeSelection(
  current: AgentSelection,
  machine: AgentMachine,
  harness?: AgentHarness,
) {
  if (!machine.online) return null;
  const { machineId } = machine;
  if (
    harness &&
    (machineId !== current.machineId || !machine.harnesses.some((h) => h.harness === harness))
  )
    return null;
  if (machineId === current.machineId && (!harness || harness === current.harness)) return current;
  return { ...emptySelection, machineId, harness: harness ?? null };
}

function duplicates(values: string[]) {
  const seen = new Set<string>();
  const repeated = new Set<string>();
  for (const value of values) {
    if (seen.has(value)) repeated.add(value);
    seen.add(value);
  }
  return repeated;
}

export function machineChoices(machines: AgentMachine[], query = "") {
  const repeated = duplicates(machines.map((m) => m.name));
  const short = ({ name, machineId }: AgentMachine) => name + " · " + machineId.slice(0, 8);
  const collisions = duplicates(machines.map(short));
  const term = query.trim().toLowerCase();
  return machines
    .map((machine) => {
      if (!repeated.has(machine.name)) return { machine, label: machine.name };
      const label = short(machine);
      return {
        machine,
        label: collisions.has(label) ? machine.name + " · " + machine.machineId : label,
      };
    })
    .filter(
      ({ machine, label }) =>
        label.toLowerCase().includes(term) || machine.machineId.includes(term),
    )
    .sort((a, b) => Number(b.machine.online) - Number(a.machine.online));
}

export interface CatalogRow {
  selection: AgentSelection;
  session?: AgentSession;
  task?: AgentTaskSummary;
  title?: string;
  updated: number;
}

interface SessionGroup {
  workspaceId: string;
  workspace?: AgentWorkspace;
  canCreate: boolean;
  label: string;
  rows: CatalogRow[];
  updated: number;
}

const leaf = ({ path }: AgentWorkspace) => path.split("/").at(-1) || path;
const rowId = ({ selection }: CatalogRow) => selection.sessionId ?? selection.taskId!;

/** 同名仅影响显示。未绑定任务用 taskId，bound 一到就按原生四元组合并。 */
export function groupSessions(view: AgentSessionView, query: string): SessionGroup[] {
  const { catalog, selection, transcript } = view;
  const { machine, harness } = selectedMachine(view.machines, selection);
  if (!machine || !harness) return [];
  const scope = { machineId: machine.machineId, harness: harness.harness };
  const rows = new Map<string, CatalogRow>();
  for (const session of catalog?.sessions ?? []) {
    const { workspaceId, sessionId, title, updatedAt } = session;
    const next = { ...scope, workspaceId, sessionId, taskId: null };
    rows.set(targetKey(next), { selection: next, session, title, updated: Date.parse(updatedAt) });
  }
  const tasks = [...machine.activeTasks];
  const finished = transcript?.terminal ? transcript.taskId : null;
  if (
    view.task &&
    view.busy &&
    !transcript?.terminal &&
    !tasks.some((t) => t.taskId === view.task?.taskId)
  )
    tasks.push(view.task);
  let current = targetKey(selection);
  for (const task of tasks) {
    if (
      task.machineId !== scope.machineId ||
      task.harness !== scope.harness ||
      !isRunning(task) ||
      task.taskId === finished
    )
      continue;
    const { workspaceId, taskId } = task;
    const isCurrent = selection.taskId === taskId && selection.workspaceId === workspaceId;
    const next = {
      ...scope,
      workspaceId,
      sessionId: (isCurrent ? selection.sessionId : null) ?? task.sessionId ?? null,
      taskId,
    };
    const key = targetKey(next);
    if (isCurrent) current = key;
    const row = rows.get(key);
    if (!row && !isGeneration(task)) continue;
    rows.set(key, {
      ...row,
      selection: next,
      task,
      updated: Math.max(row?.updated ?? 0, Date.parse(task.updatedAt)),
    });
  }
  if (
    selection.taskId &&
    selection.workspaceId &&
    !rows.has(current) &&
    (selection.sessionId ? view.task?.action === "create" : selection.taskId !== finished)
  ) {
    rows.set(current, { selection, updated: view.task ? Date.parse(view.task.updatedAt) : 0 });
  }
  const selected = rows.get(current);
  if (selected && transcript?.title) selected.title ??= transcript.title;

  const workspaces = catalog?.workspaces ?? [];
  const create =
    !!readyMachine(view, "create") && (!catalog?.modelSelection || !!catalog.models?.length);
  const repeated = duplicates(workspaces.map(leaf));
  const groups = new Map<string, SessionGroup>();
  for (const workspace of workspaces) {
    const name = leaf(workspace);
    groups.set(workspace.workspaceId, {
      workspace,
      workspaceId: workspace.workspaceId,
      canCreate: create && workspace.available,
      label: repeated.has(name) ? workspace.path : name,
      rows: [],
      updated: 0,
    });
  }
  const term = query.trim().toLowerCase();
  for (const row of rows.values()) {
    const workspaceId = row.selection.workspaceId!;
    let group = groups.get(workspaceId);
    if (!group) {
      group = { workspaceId, label: workspaceId, canCreate: false, rows: [], updated: 0 };
      groups.set(workspaceId, group);
    }
    group.updated = Math.max(group.updated, row.updated);
    if (
      !term ||
      row.title?.toLowerCase().includes(term) ||
      group.workspace?.path.toLowerCase().includes(term)
    )
      group.rows.push(row);
  }
  const visible = [...groups.values()].filter(
    (g) => !term || g.rows.length || g.workspace?.path.toLowerCase().includes(term),
  );
  for (const group of visible) {
    group.rows.sort((a, b) => b.updated - a.updated || rowId(a).localeCompare(rowId(b)));
  }
  return visible.sort(
    (a, b) => b.updated - a.updated || a.workspaceId.localeCompare(b.workspaceId),
  );
}
