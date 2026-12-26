import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@/lib/api-client";
import { clearAgentSelection } from "@/lib/agent-selection";
import { getSessionVersion } from "@/lib/token-store";
import type {
  AgentCatalogPage,
  AgentEvent,
  AgentMachine,
  AgentSelection,
  AgentTaskInput,
  AgentTaskSummary,
} from "@/lib/types";
import { buildTask, canSend } from "./actions";
import { canCompose, canSubmit, groupSessions } from "./catalog";
import { toMessages } from "./messages";
import { resolveReplay } from "./recovery";
import { createTranscript, applyEvent } from "./transcript";
import { createAgentSession } from "./use-agent-session";

const directory = { machineId: "m1", harness: "codex", workspaceId: "w1" } as const;
const target = { ...directory, sessionId: "s1" };
const selection = { ...target, taskId: "r1" };
const other = { ...target, sessionId: "s2", taskId: null };
const time = "2026-12-23T15:00:01Z";
const task: AgentTaskSummary = {
  ...selection,
  action: "send",
  createdAt: time,
  updatedAt: time,
  state: "running",
  lastSeq: 3,
};
const send: AgentTaskInput = { ...selection, action: "send", text: "问题" };
const machine: AgentMachine = {
  machineId: "m1",
  name: "Mac",
  os: "darwin",
  arch: "arm64",
  version: "1",
  online: true,
  lastSeenAt: time,
  activeTasks: [],
  harnesses: [
    {
      harness: "codex",
      version: "1",
      status: "ready",
      capabilities: ["send", "create", "history", "rename", "archive"],
      catalogId: "c1",
      parts: 1,
      workspaceCount: 1,
      sessionCount: 2,
    },
  ],
};
const catalog: AgentCatalogPage = {
  catalogId: "c1",
  part: 0,
  parts: 1,
  workspaces: [{ workspaceId: "w1", path: "/private", available: true }],
  sessions: ["s1", "s2"].map((sessionId) => ({
    workspaceId: "w1",
    sessionId,
    title: "旧标题",
    updatedAt: time,
    busy: false,
    capabilities: ["send", "rename", "archive"],
  })),
};
const events: AgentEvent[] = [
  { taskId: "r1", seq: 1, type: "history", messages: [], before: null },
  { taskId: "r1", seq: 2, type: "user", messageId: "u1", text: "问题", createdAt: time },
  { taskId: "r1", seq: 3, type: "delta", messageId: "a1", text: "回" },
  { taskId: "r1", seq: 4, type: "delta", messageId: "a1", text: "答" },
  { taskId: "r1", seq: 5, type: "done", sessionId: "s1" },
];
const key = "aris.agent.selection.v1.7";
const native = {
  ...catalog,
  sessions: catalog.sessions.map((s) => ({
    ...s,
    capabilities: machine.harnesses[0].capabilities,
  })),
};
const tick = (ms = 0) => vi.advanceTimersByTimeAsync(ms);
const stops: (() => void)[] = [];
function open(saved?: AgentSelection, userId = 7) {
  if (saved) localStorage.setItem(key, JSON.stringify(saved));
  const session = createAgentSession(userId);
  const stop = session.subscribe(() => {});
  stops.push(stop);
  return { view: session.getSnapshot, refresh: session.refresh, stop };
}
function snapshot() {
  const selection = JSON.parse(localStorage.getItem(key) ?? "null");
  const prefix = "aris.agent.pending.v1.7.";
  const pendingTaskIds: string[] = [];
  const pendingMachines = new Map<string, string>();
  for (const [name, value] of net.storage) {
    if (!name.startsWith(prefix)) continue;
    const id = name.slice(prefix.length);
    if (value !== id) {
      const saved = JSON.parse(value);
      const { taskId, machineId } = saved;
      expect(name).toBe(prefix + taskId);
      expect(machineId).toEqual(expect.any(String));
      expect(saved).toStrictEqual({ taskId, machineId });
      pendingMachines.set(taskId, machineId);
    } else expect(name).toBe(prefix + value);
    pendingTaskIds.push(id);
  }
  if (selection) {
    expect(selection).not.toHaveProperty("pendingTaskIds");
    expect(selection).not.toHaveProperty("pendingMachines");
  }
  return pendingTaskIds.length
    ? { ...selection, pendingTaskIds, pendingMachines: Object.fromEntries(pendingMachines) }
    : selection;
}
function rejected(code: number) {
  return new ApiError(200, JSON.stringify({ error: { code, message: "拒绝" } }));
}
function summary(input: AgentTaskInput): AgentTaskSummary {
  return {
    ...task,
    action: input.action,
    taskId: input.taskId,
    sessionId: input.action === "create" ? undefined : input.sessionId,
    lastSeq: 0,
    state: "queued",
  };
}
function setup() {
  const storage = new Map<string, string>();
  vi.stubGlobal("window", new EventTarget());
  vi.stubGlobal("localStorage", {
    get length() {
      return storage.size;
    },
    key: (index: number) => [...storage.keys()][index] ?? null,
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
    removeItem: (key: string) => storage.delete(key),
  });
  vi.useFakeTimers();
  const list = vi.spyOn(api, "listAgentMachines").mockResolvedValue([machine]);
  const page = vi.spyOn(api, "getAgentCatalog").mockResolvedValue(catalog);
  const latest = vi.spyOn(api, "getLatestAgentTask").mockResolvedValue(null);
  const post = vi.spyOn(api, "submitAgentTask").mockImplementation(async (input) => summary(input));
  const get = vi.spyOn(api, "getAgentTask").mockResolvedValue(task);
  const stream = vi.spyOn(api, "streamAgentTask").mockImplementation(async function* (id, after) {
    for (const event of events.slice(after)) yield { ...event, taskId: id };
  });
  return { list, page, latest, post, get, stream, storage };
}
let net: ReturnType<typeof setup>;
beforeEach(() => {
  net = setup();
});
afterEach(() => {
  for (const stop of stops.splice(0)) stop();
  vi.restoreAllMocks();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const offline = { ...machine, online: false, harnesses: [], activeTasks: [] };
const models = [
  { key: "a", name: "A", efforts: ["low"] },
  { key: "b", name: "B", efforts: ["low", "high"] },
  { key: "c", name: "C", efforts: [] },
];
const withModels = {
  ...catalog,
  modelSelection: true,
  models,
  sessions: [
    { ...catalog.sessions[0], followNative: undefined, modelKey: "a", effort: "low" },
    catalog.sessions[1],
  ],
};

describe("恢复与选模的跨刷新边界", () => {
  function publish(catalogId: string, page: AgentCatalogPage, protocolVersion?: number) {
    net.list.mockResolvedValue([
      {
        ...machine,
        ...(protocolVersion && { protocolVersion }),
        harnesses: [{ ...machine.harnesses[0], catalogId }],
      },
    ]);
    net.page.mockResolvedValue({ ...page, catalogId });
  }

  const choice = { modelKey: "b", effort: "high" };
  const start = { ...target, taskId: null };

  it("固定 off 规范化后无档模型可续聊，真正撤档仍需重选", async () => {
    const session = { ...catalog.sessions[0], modelKey: "c", followNative: undefined };
    publish("c1", { ...withModels, sessions: [session] }, 2);
    const { view, refresh } = open(start);
    await tick();
    expect(canSubmit(view(), { ...send, modelKey: "c" })).toBe(true);
    publish("c2", { ...withModels, sessions: [{ ...session, effort: "off" }] }, 2);
    await refresh();
    expect(view().modelIssue).toBe("unavailable_effort");
    expect(canSubmit(view(), { ...send, modelKey: "c", effort: "off" })).toBe(false);
  });

  it("仅选 B 成功后确认原生档位，重开可续聊，后台切 C 不再被草稿覆盖", async () => {
    const session = { ...catalog.sessions[0], modelKey: "b", followNative: undefined };
    publish("c1", { ...withModels, sessions: [session] }, 2);
    const { view, refresh } = open(start);
    await tick();
    expect(view().modelIssue).toBe("missing_effort");
    view().setModelChoice({ modelKey: "b" });
    publish("c2", { ...withModels, sessions: [{ ...session, nativeEffort: true }] }, 2);
    await view().submit({ ...send, modelKey: "b" });
    const reopened = open(start);
    await tick();
    expect(reopened.view().modelIssue).toBeUndefined();
    expect(reopened.view().modelChoice).toStrictEqual({ modelKey: "b" });
    expect(canSubmit(reopened.view(), { ...send, modelKey: "b" })).toBe(true);
    publish("c3", { ...withModels, sessions: [{ ...session, modelKey: "c" }] }, 2);
    await refresh();
    expect(view().modelChoice).toStrictEqual({ modelKey: "c" });
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("切走后目录确认 B，再由其他浏览器改为 C，返回不能用旧 B 覆盖", async () => {
    const done = Promise.withResolvers<void>();
    net.page.mockResolvedValue(withModels);
    net.stream.mockImplementationOnce(async function* () {
      yield* events.slice(0, 3);
      await done.promise;
      yield* events.slice(3);
    });
    const { view, refresh } = open(start);
    await tick();
    view().setModelChoice(choice);
    const posting = expect(view().submit({ ...send, ...choice })).rejects.toMatchObject({
      name: "AbortError",
    });
    await tick();
    view().select(other);
    await tick();
    done.resolve();
    await posting;
    view().setModelChoice({ modelKey: "a", effort: "low" });
    publish("c2", {
      ...withModels,
      sessions: [
        { ...catalog.sessions[0], followNative: undefined, ...choice },
        catalog.sessions[1],
      ],
    });
    await refresh();
    publish("c3", {
      ...withModels,
      sessions: [
        { ...catalog.sessions[0], followNative: undefined, modelKey: "c", effort: undefined },
        catalog.sessions[1],
      ],
    });
    await refresh();
    expect(view().modelChoice).toEqual({ modelKey: "a", effort: "low" });
    view().select(start);
    await tick();
    expect(view().modelChoice).toEqual({ modelKey: "c" });
    expect(canSubmit(view(), { ...send, ...choice })).toBe(false);
    expect(canSubmit(view(), { ...send, modelKey: "c" })).toBe(true);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it.each(["latest", "活动摘要", "另选低档"])(
    "创建的目录确认早于绑定，迟到的 %s 不用已确认的 B/high 覆盖新偏好",
    async (mode) => {
      const fresh = { ...directory, sessionId: null, taskId: null };
      const gate = Promise.withResolvers<void>();
      net.page.mockResolvedValue({ ...withModels, sessions: [catalog.sessions[1]] });
      net.stream.mockImplementationOnce(async function* (taskId) {
        await gate.promise;
        yield { taskId, seq: 1, type: "bound", sessionId: "s1" };
      });
      const { view, refresh } = open(fresh);
      await tick();
      view().setModelChoice(choice);
      const sent = expect(
        view().submit(buildTask(fresh, { action: "create", text: "问题" }, "r1", choice)),
      ).rejects.toMatchObject({ name: "AbortError" });
      await tick();
      view().setDraft("下一条");
      view().select(other);
      gate.resolve();
      await sent;
      await tick();
      const session = { ...catalog.sessions[0], followNative: undefined };
      publish("c2", { ...withModels, sessions: [{ ...session, ...choice }, catalog.sessions[1]] });
      await refresh();
      const bound = { ...task, action: "create" } as const;
      if (mode === "活动摘要") {
        net.list.mockResolvedValueOnce([{ ...view().machines[0], activeTasks: [bound] }]);
        await refresh();
      }
      net.latest.mockResolvedValue({ ...bound, state: "succeeded", lastSeq: 5 });
      if (mode === "另选低档") net.latest.mockResolvedValueOnce(null);
      view().select(start);
      await tick();
      const low = { modelKey: "b", effort: "low" };
      if (mode === "另选低档") {
        view().setModelChoice(low);
        await refresh();
        await tick();
      }
      expect(view().selection).toEqual(selection);
      expect(view().draft).toBe("下一条");
      expect(view().modelChoice).toEqual(mode === "另选低档" ? low : choice);
      publish("c3", { ...withModels, sessions: [{ ...session, modelKey: "c" }] });
      await refresh();
      const next = buildTask(
        selection,
        { action: "send", text: view().draft },
        "r2",
        view().modelChoice,
      );
      expect(next).toEqual({
        ...target,
        taskId: "r2",
        action: "send",
        text: "下一条",
        ...(mode === "另选低档" ? low : { modelKey: "c" }),
      });
      expect(canSubmit(view(), next)).toBe(true);
      expect(canSubmit(view(), { ...send, ...choice })).toBe(false);
      expect(net.post).toHaveBeenCalledTimes(1);
    },
  );

  it.each(["回执未知", "正常受理", "重新选 B/high"])(
    "创建%s，另一端改 C 后才核实原 ID，不把已发送的 B/high 当作新草稿",
    async (mode) => {
      const fresh = { ...directory, sessionId: null, taskId: null };
      const create = buildTask(fresh, { action: "create", text: "首问" }, "create-1", choice);
      const queued = summary(create);
      const created = { ...queued, state: "succeeded", sessionId: "s1", lastSeq: 2 } as const;
      const remote = { ...task, taskId: "remote-2", state: "succeeded", lastSeq: 5 } as const;
      const gate = Promise.withResolvers<void>();
      const accepted = mode === "正常受理";
      net.page.mockResolvedValue({ ...withModels, sessions: [catalog.sessions[1]] });
      net.get.mockRejectedValue(Error("暂时无法核实"));
      if (accepted) {
        net.stream.mockImplementationOnce(async function* (taskId) {
          await gate.promise;
          yield { taskId, seq: 1, type: "bound", sessionId: "s1" };
        });
      } else net.post.mockReturnValueOnce(gate.promise.then(() => queued));
      const { view, refresh } = open(fresh);
      await tick();
      view().setDraft("首问");
      view().setModelChoice(choice);
      const sent = expect(view().submit(create)).rejects.toMatchObject({ name: "AbortError" });
      await tick();
      expect(view().draft).toBe(accepted ? "" : "首问");
      view().setDraft("下一条");
      net.list.mockResolvedValue([{ ...machine, activeTasks: [queued] }]);
      view().select(other);
      gate.resolve();
      await sent;
      await tick();
      if (accepted) {
        const row = groupSessions(view(), "")[0].rows.find((r) => r.task?.taskId === "create-1")!;
        view().select(row.selection);
        await tick();
      }
      const session = { ...catalog.sessions[0], followNative: undefined };
      publish("c2", { ...withModels, sessions: [{ ...session, ...choice }, catalog.sessions[1]] });
      await refresh();
      await tick();
      expect(view().catalog?.sessions[0]).toMatchObject(choice);
      expect(net.get).toHaveBeenCalledWith("create-1", expect.any(AbortSignal));
      publish("c3", {
        ...withModels,
        sessions: [{ ...session, modelKey: "c" }, catalog.sessions[1]],
      });
      net.latest.mockImplementation(async (t) => (t.sessionId === "s1" ? remote : null));
      await refresh();
      await tick();
      expect(view().catalog?.sessions[0].modelKey).toBe("c");
      const manual = mode === "重新选 B/high";
      if (manual) {
        view().select(start);
        await tick();
        expect(view().modelChoice).toEqual({ modelKey: "c" });
        view().setModelChoice(choice);
        view().setDraft("另写");
      }
      net.get.mockResolvedValue(created);
      if (accepted) {
        net.stream.mockImplementationOnce(async function* (taskId) {
          yield { taskId, seq: 1, type: "bound", sessionId: "s1" };
          yield { taskId, seq: 2, type: "done", sessionId: "s1" };
        });
      }
      const lookups = net.get.mock.calls.length;
      await refresh();
      await tick();
      expect(net.get).toHaveBeenCalledTimes(lookups + 1);
      expect(new Set(net.get.mock.calls.map(([id]) => id))).toEqual(new Set(["create-1"]));
      expect(snapshot().pendingTaskIds).toBeUndefined();
      if (accepted) await refresh();
      else if (!manual) view().select(start);
      await tick();
      expect(view().selection).toEqual({ ...target, taskId: "remote-2" });
      expect(view().draft).toBe(manual ? "另写" : "下一条");
      const next = buildTask(
        view().selection,
        { action: "send", text: view().draft },
        "next-3",
        view().modelChoice,
      );
      expect(next).toEqual({
        ...target,
        taskId: "next-3",
        action: "send",
        text: manual ? "另写" : "下一条",
        ...(manual ? choice : { modelKey: "c" }),
      });
      expect(canSubmit(view(), next)).toBe(true);
      expect(canSubmit(view(), { ...send, ...choice })).toBe(manual);
      expect(net.post.mock.calls.map(([input]) => input)).toEqual([create]);
    },
  );

  it.each(["create", "send"] as const)("明确未执行 %s 后原文可重选，不自动重发", async (action) => {
    net.page.mockResolvedValue(withModels);
    const dest = action === "create" ? { ...start, sessionId: null } : start;
    const { view } = open(dest);
    await tick();
    const text = " 原文\n第二行  ";
    view().setModelChoice(choice);
    view().setDraft(text);
    publish("c2", { ...withModels, models: [models[0], models[2]], sessions: native.sessions });
    net.stream
      .mockImplementationOnce(async function* (taskId) {
        yield { type: "error", taskId, reason: "target_changed", seq: 1 };
      })
      .mockImplementation(async function* (taskId) {
        yield { type: "history", taskId, seq: 1, messages: [], before: null };
        yield { type: "done", taskId, seq: 2, sessionId: "s1" };
      });
    await expect(view().submit(buildTask(dest, { action, text }, "r1", choice))).rejects.toThrow(
      "target_changed",
    );
    if (action === "create") expect(snapshot()).toEqual(dest);
    expect(view().draft).toBe(text);
    expect(JSON.stringify(snapshot())).not.toContain("原文");
    expect(canCompose(view())).toBe(true);
    expect(canSend(view())).toBe(false);
    view().setModelChoice({ modelKey: "c" });
    expect(canSend(view())).toBe(true);
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(
      action === "send" ? ["send", "history"] : ["create"],
    );
  });

  it.each(["改写并重选", "清空", "只改正文", "只重选", "无提交来源", "未另写"])(
    "从同目录新建返回未绑定的旧任务，首帧拒绝后保留最新草稿和设置：%s",
    async (mode) => {
      const fresh = { ...directory, sessionId: null, taskId: null };
      const create = buildTask(fresh, { action: "create", text: "旧稿 A" }, "r1", choice);
      const active = summary(create);
      net.page.mockResolvedValue(withModels);
      net.get.mockResolvedValue(active);
      net.stream.mockImplementation(async function* (taskId) {
        net.list.mockResolvedValue([machine]);
        yield { type: "error", taskId, reason: "target_changed", seq: 1 };
      });
      const local = mode !== "无提交来源";
      const { view, refresh } = open(fresh);
      await tick();
      net.list.mockResolvedValue([{ ...machine, activeTasks: [active] }]);
      if (local) {
        const gate = Promise.withResolvers<void>();
        net.stream.mockImplementationOnce(async function* () {
          await gate.promise;
          yield* [];
        });
        view().setDraft("旧稿 A");
        view().setModelChoice(choice);
        const sent = expect(view().submit(create)).rejects.toMatchObject({ name: "AbortError" });
        await tick();
        expect(snapshot()).toEqual({ ...fresh, taskId: "r1" });
        expect(view().draft).toBe("");
        view().select(fresh);
        gate.resolve();
        await sent;
        await tick();
      } else await refresh();

      expect(canCompose(view())).toBe(true);
      const edited = mode !== "未另写" && mode !== "只重选";
      const changed = ["改写并重选", "只重选", "无提交来源"].includes(mode);
      if (edited) view().setDraft("新稿 B");
      if (mode === "清空") view().setDraft("");
      if (changed) view().setModelChoice({ modelKey: "c" });
      const draft = mode === "未另写" ? "旧稿 A" : edited && mode !== "清空" ? "新稿 B" : "";
      const model = mode === "未另写" ? choice : changed ? { modelKey: "c" } : undefined;
      const row = groupSessions(view(), "")[0].rows.find((r) => r.task?.taskId === "r1")!;
      view().select(row.selection);
      expect(view().selection).toEqual({ ...fresh, taskId: "r1" });
      expect(view().draft).toBe("");
      expect(view().modelChoice).toEqual(local ? choice : undefined);
      await tick();
      expect(net.get).toHaveBeenCalledWith("r1", expect.any(AbortSignal));
      expect(net.stream).toHaveBeenLastCalledWith(
        "r1",
        0,
        expect.any(AbortSignal),
        expect.any(Function),
      );
      expect(view().transcript?.reason).toBe("target_changed");
      expect(snapshot()).toEqual(fresh);
      expect(view()).toMatchObject({ selection: fresh, draft, modelChoice: model, busy: false });
      view().select(other);
      await tick();
      view().select(fresh);
      await tick();
      expect(view()).toMatchObject({ draft, modelChoice: model });
      expect(net.post.mock.calls.map(([input]) => input)).toEqual(local ? [create] : []);
    },
  );

  it.each([
    ["codex", 2, false],
    ["pi", 3, false],
    ["codex", 2, true],
    ["pi", 3, true],
  ] as const)("%s 撤档后回读只提供手动取回原文，断流 %s %s", async (harness, seq, retry) => {
    const dest = { ...start, harness };
    const input = { ...send, harness, ...choice };
    net.list.mockResolvedValue([{ ...machine, harnesses: [{ ...machine.harnesses[0], harness }] }]);
    net.page.mockResolvedValue({ ...withModels, sessions: native.sessions });
    net.post.mockImplementation(async (input) => ({ ...summary(input), harness }));
    net.get.mockResolvedValue({
      ...task,
      harness,
      state: "failed",
      reason: "target_changed",
      lastSeq: seq,
    });
    net.stream.mockImplementation(async function* (taskId, after) {
      if (taskId !== send.taskId) {
        yield { type: "history", taskId, seq: 1, messages: [], before: null };
        yield { type: "done", taskId, seq: 2, sessionId: "s1" };
        return;
      }
      yield* events.slice(after, seq - 1);
      if (retry && !after) return;
      yield { type: "error", taskId, reason: "target_changed", seq };
    });
    const { view } = open(dest);
    await tick();
    view().setModelChoice(choice);
    view().setDraft(send.text);
    const rejected = expect(view().submit(input)).rejects.toThrow("target_changed");
    await tick(2500);
    await rejected;
    expect(view().draft).toBe("");
    expect(view().transcript?.user).toBeNull();
    expect(view().recoverDraft).toBeTypeOf("function");
    expect(JSON.stringify([...net.storage])).not.toContain(send.text);
    const original = view().recoverDraft;
    view().select({ ...other, harness });
    await tick();
    original?.();
    expect(view().draft).toBe("");
    expect(view().recoverDraft).toBeUndefined();
    view().select(dest);
    await tick();
    const recover = view().recoverDraft;
    recover?.();
    expect(view().draft).toBe(send.text);
    expect(view().recoverDraft).toBeUndefined();
    view().setDraft("新稿");
    recover?.();
    expect(view().draft).toBe("新稿");
    expect(net.post.mock.calls.filter(([i]) => i.action === "send")).toHaveLength(1);
  });

  it.each(["未编辑", "另写", "清空"])(
    "新建绑定后再拒绝，取回入口尊重正式会话中的操作：%s",
    async (mode) => {
      const fresh = { ...directory, sessionId: null, taskId: null };
      const { view } = open(fresh);
      await tick();
      view().setDraft(send.text);
      net.stream.mockImplementationOnce(async function* (taskId) {
        yield { type: "bound", taskId, sessionId: target.sessionId, seq: 1 };
        if (mode !== "未编辑") view().setDraft("下一条");
        if (mode === "清空") view().setDraft("");
        yield { type: "error", taskId, reason: "target_changed", seq: 2 };
      });
      const input = buildTask(fresh, { action: "create", text: send.text }, "r1");
      await expect(view().submit(input)).rejects.toThrow("target_changed");
      expect(view().selection.sessionId).toBe(target.sessionId);
      expect(view().draft).toBe(mode === "另写" ? "下一条" : "");
      if (mode === "未编辑") {
        view().recoverDraft?.();
        expect(view().draft).toBe(send.text);
      }
      expect(view().recoverDraft).toBeUndefined();
      expect(net.post).toHaveBeenCalledTimes(1);
    },
  );

  it("已收到用户帧后才 target_changed 不恢复或重发提问", async () => {
    const { view } = open(start);
    await tick();
    view().setDraft(send.text);
    net.stream.mockImplementationOnce(async function* (taskId) {
      yield* events.slice(0, 2);
      yield { type: "error", taskId, reason: "target_changed", seq: 3 };
    });
    await expect(view().submit(send)).rejects.toThrow("target_changed");
    expect(view().draft).toBe("");
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["send", "下一条"],
    ["send", ""],
    ["create", "下一条"],
    ["create", ""],
  ] as const)("明确未执行 %s 也不覆盖已改写的草稿：%s", async (action, draft) => {
    const dest = action === "create" ? { ...start, sessionId: null } : start;
    const { view } = open(dest);
    await tick();
    view().setDraft(send.text);
    net.stream.mockImplementationOnce(async function* (taskId) {
      view().setDraft("已改写");
      view().setDraft(draft);
      yield { type: "error", taskId, reason: "target_changed", seq: 1 };
    });
    const input = buildTask(dest, { action, text: send.text }, "r1");
    await expect(view().submit(input)).rejects.toThrow("target_changed");
    expect(view().draft).toBe(draft);
  });

  it("流式回复逐条推进，首字、终态立即显示，后续最多每帧通知一次，后台有最长等待", async () => {
    let frame: FrameRequestCallback | undefined;
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
      frame = cb;
      return 1;
    });
    vi.stubGlobal("cancelAnimationFrame", () => {
      frame = undefined;
    });
    const resume = Promise.withResolvers<void>();
    const finish = Promise.withResolvers<void>();
    net.stream.mockImplementationOnce(async function* (taskId) {
      yield* events.slice(0, 4);
      yield { ...events[3], seq: 5 };
      await resume.promise;
      yield { ...events[3], seq: 6 };
      await finish.promise;
      yield { ...events[3], seq: 7 };
      yield { taskId, type: "done", seq: 8, sessionId: "s1" };
    });
    const session = createAgentSession(7);
    const view = session.getSnapshot;
    const seen = new Set<number>();
    localStorage.setItem(key, JSON.stringify(start));
    stops.push(
      session.subscribe(() => {
        const seq = view().transcript?.lastAppliedSeq;
        if (seq) seen.add(seq);
      }),
    );
    await tick();
    view().setDraft(send.text);
    const sent = view().submit(send);
    await tick();
    expect(view().transcript?.lastAppliedSeq).toBe(5);
    expect(seen.has(3)).toBe(true);
    expect(seen.has(4) || seen.has(5)).toBe(false);
    frame?.(10);
    expect(seen.has(5)).toBe(true);
    resume.resolve();
    await tick(60);
    expect(seen.has(6)).toBe(true);
    finish.resolve();
    await sent;
    expect(seen.has(7)).toBe(false);
    expect(seen.has(8)).toBe(true);
    expect(frame).toBeUndefined();
    expect(toMessages(view().transcript!).at(-1)?.message.content).toBe("回答答答答");
  });

  it("撤档目录先到、失败后到，不锁住已经更新的同一版本", async () => {
    net.page.mockResolvedValue(withModels);
    const error = Promise.withResolvers<void>();
    net.stream.mockImplementationOnce(async function* () {
      await error.promise;
      yield { type: "error", reason: "target_changed", seq: 1, taskId: "r1" };
    });
    net.get.mockResolvedValue({ ...task, lastSeq: 0 });
    const { view, refresh } = open(start);
    await tick();
    view().setModelChoice(choice);
    view().setDraft(send.text);
    const rejected = expect(view().submit({ ...send, ...choice })).rejects.toThrow(
      "target_changed",
    );
    await tick();
    publish("c2", { ...withModels, models: [models[0], { ...models[1], efforts: ["low"] }] });
    await refresh();
    expect(view().modelIssue).toBe("unavailable_effort");
    error.resolve();
    await rejected;
    expect(view().draft).toBe(send.text);
    view().setDraft("仍需重选");
    expect(canSend(view())).toBe(false);
    view().setModelChoice({ modelKey: "a", effort: "low" });
    expect(canSend(view())).toBe(true);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it.each(["回执前", "订阅中", "回执丢失后", "目录暂缺"])(
    "沿用 B 时%s换到有效 C，迟到的 target_changed 不锁住 c2",
    async (stage) => {
      net.page.mockResolvedValue({
        ...withModels,
        sessions: [{ ...catalog.sessions[0], followNative: undefined, ...choice }],
      });
      const { view, refresh } = open(start);
      await tick();
      expect(view().modelChoice).toEqual(choice);
      const gate = Promise.withResolvers<void>();
      const input = { ...send, ...choice };
      if (stage === "回执前")
        net.post.mockImplementationOnce(async () => {
          await gate.promise;
          return summary(input);
        });
      if (stage === "回执丢失后") {
        net.post.mockRejectedValueOnce(Error("lost"));
        net.get.mockRejectedValueOnce(Error("lost"));
      }
      net.get.mockResolvedValue({ ...task, lastSeq: 0 });
      net.stream.mockImplementationOnce(async function* () {
        await gate.promise;
        yield { type: "error", taskId: "r1", seq: 1, reason: "target_changed" };
      });
      const result = expect(view().submit(input)).rejects.toThrow(
        stage === "回执丢失后" ? "lost" : "target_changed",
      );
      await tick();
      publish("c2", {
        ...withModels,
        models: [models[0], { ...models[1], efforts: ["low"] }, models[2]],
        sessions: [
          { ...catalog.sessions[0], modelKey: "c", effort: undefined, followNative: undefined },
        ],
      });
      if (stage === "目录暂缺") net.list.mockResolvedValueOnce([{ ...machine, harnesses: [] }]);
      await refresh();
      if (stage === "目录暂缺") expect(view().catalog).toBeNull();
      else expect(view().modelChoice).toEqual({ modelKey: "c" });
      gate.resolve();
      await result;
      await tick();
      net.latest.mockResolvedValue({
        ...task,
        state: "failed",
        reason: "target_changed",
        lastSeq: 1,
      });
      await refresh();
      expect(view().catalog?.catalogId).toBe("c2");
      expect(view().modelChoice).toEqual({ modelKey: "c" });
      expect(view().modelIssue).toBeUndefined();
      expect(view().transcript?.reason).toBe("target_changed");
      expect(canCompose(view())).toBe(true);
      view().setDraft("新问题");
      view().setModelChoice({ modelKey: "a", effort: "low" });
      expect(view().modelChoice).toEqual({ modelKey: "a", effort: "low" });
      expect(canSend(view())).toBe(true);
      expect(net.post).toHaveBeenCalledTimes(1);
    },
  );

  it.each(["有效 C", "失效 B 草稿", "同版未收错"])(
    "跨会话发送后回放 target_changed：%s",
    async (mode) => {
      const savedC = {
        ...catalog.sessions[0],
        modelKey: "c",
        effort: undefined,
        followNative: undefined,
      };
      const second = { ...savedC, sessionId: "s2" };
      const first =
        mode === "失效 B 草稿"
          ? withModels.sessions[0]
          : { ...catalog.sessions[0], followNative: undefined, ...choice };
      net.page.mockResolvedValue({ ...withModels, sessions: [first, second] });
      const next = {
        ...withModels,
        models: [models[0], { ...models[1], efforts: ["low"] }, models[2]],
        sessions: [savedC, second],
      };
      const gate = Promise.withResolvers<void>();
      net.get.mockResolvedValue({ ...task, lastSeq: 0 });
      net.stream.mockImplementation(async function* (taskId) {
        if (taskId === "r2") yield { type: "done", sessionId: "s2", taskId, seq: 1 };
        else {
          await gate.promise;
          yield { type: "error", reason: "target_changed", taskId, seq: 1 };
        }
      });
      const { view, refresh } = open(start);
      await tick();
      if (mode === "失效 B 草稿") view().setModelChoice(choice);
      const sent = view().submit({ ...send, ...choice });
      await tick();
      if (mode === "同版未收错") {
        view().select(other);
        gate.resolve();
        await expect(sent).rejects.toMatchObject({ name: "AbortError" });
      } else {
        publish("c2", next);
        await refresh();
        gate.resolve();
        await expect(sent).rejects.toThrow("target_changed");
        expect(canCompose(view())).toBe(true);
        view().select(other);
      }
      await tick();
      await view().submit({ ...send, sessionId: "s2", taskId: "r2", modelKey: "c" });
      net.latest.mockResolvedValue({
        ...task,
        state: "failed",
        reason: "target_changed",
        lastSeq: 1,
      });
      view().select(start);
      await tick();
      expect(view().transcript?.reason).toBe("target_changed");
      if (mode === "同版未收错") {
        expect(canCompose(view())).toBe(false);
        publish("c2", next);
      }
      await refresh();
      expect(view().catalog?.catalogId).toBe("c2");
      expect(canCompose(view())).toBe(true);
      view().setDraft("下一轮");
      if (mode === "失效 B 草稿") {
        expect(view().modelIssue).toBe("unavailable_effort");
        expect(canSend(view())).toBe(false);
      } else expect(view().modelChoice).toEqual({ modelKey: "c" });
      view().setModelChoice({ modelKey: "a", effort: "low" });
      expect(view().modelChoice).toEqual({ modelKey: "a", effort: "low" });
      expect(canSend(view())).toBe(true);
      expect(net.post.mock.calls.map(([input]) => input.taskId)).toEqual(["r1", "r2"]);
    },
  );

  it("来源未知的 target_changed 仅保留任务失败，不能反推当前目录已失效", async () => {
    net.page.mockResolvedValue(withModels);
    net.latest.mockResolvedValue({
      ...task,
      state: "failed",
      reason: "target_changed",
      lastSeq: 1,
    });
    net.stream.mockImplementation(async function* (taskId) {
      yield { taskId, seq: 1, type: "error", reason: "target_changed" };
    });
    const { view, refresh } = open(selection);
    await tick();
    await refresh();
    expect(view().transcript?.reason).toBe("target_changed");
    expect(canCompose(view())).toBe(true);
    view().setDraft("重选");
    view().setModelChoice(choice);
    expect(canSend(view())).toBe(true);
    expect(net.post).not.toHaveBeenCalled();
  });

  it.each(["同 ID 另一会话", "同会话另一任务", "退出后同 ID"])(
    "提交来源隔离：%s 的回放不能借用旧提交版本",
    async (mode) => {
      net.page.mockResolvedValue({
        ...withModels,
        sessions: [
          withModels.sessions[0],
          { ...catalog.sessions[1], followNative: undefined, modelKey: "c" },
        ],
      });
      localStorage.setItem(key, JSON.stringify(start));
      const store = createAgentSession(7);
      const view = store.getSnapshot;
      const stop = store.subscribe(() => {});
      stops.push(stop);
      await tick();
      net.stream
        .mockImplementationOnce(async function* (_id, _after, signal) {
          await new Promise<void>((resolve) =>
            signal.addEventListener("abort", () => resolve(), { once: true }),
          );
          yield* [];
        })
        .mockImplementation(async function* (taskId) {
          yield { type: "error", seq: 1, taskId, reason: "target_changed" };
        });
      const submitted = expect(
        view().submit({ ...send, modelKey: "a", effort: "low" }),
      ).rejects.toMatchObject({ name: "AbortError" });
      await tick();
      const next = mode === "同 ID 另一会话" ? other : start;
      const taskId = mode === "同会话另一任务" ? "remote" : "r1";
      net.latest.mockImplementation(async ({ sessionId }) =>
        sessionId === next.sessionId
          ? { ...task, sessionId, taskId, lastSeq: 1, state: "failed", reason: "target_changed" }
          : null,
      );
      if (mode === "退出后同 ID") {
        clearAgentSelection(7);
        stop();
        localStorage.setItem(key, JSON.stringify(start));
        stops.push(store.subscribe(() => {}));
      } else {
        view().select(other);
        await tick();
        if (next === start) view().select(start);
      }
      await submitted;
      await tick();
      expect(view().transcript?.reason).toBe("target_changed");
      expect(canCompose(view())).toBe(true);
      expect(net.post).toHaveBeenCalledTimes(1);
    },
  );

  it("提交来源上限只淘汰最早的未收终态记录，仍保留同版任务保护", async () => {
    const sessions = Array.from({ length: 66 }, (_, i) => ({
      ...catalog.sessions[0],
      sessionId: `s${i + 1}`,
    }));
    net.page.mockResolvedValue({ ...catalog, sessions });
    net.stream.mockImplementation(async function* (_id, _after, signal) {
      await new Promise<void>((resolve) =>
        signal.addEventListener("abort", () => resolve(), { once: true }),
      );
      yield* [];
    });
    const { view } = open(start);
    await tick();
    for (let i = 1; i <= 65; i++) {
      const submitted = expect(
        view().submit({ ...send, taskId: `r${i}`, sessionId: `s${i}` }),
      ).rejects.toMatchObject({ name: "AbortError" });
      await tick();
      view().select({ ...start, sessionId: `s${i + 1}` });
      await submitted;
      await tick();
    }
    net.latest.mockImplementation(async ({ sessionId }) => ({
      ...task,
      sessionId,
      taskId: sessionId === "s1" ? "r1" : "r2",
      lastSeq: 1,
      state: "failed",
      reason: "target_changed",
    }));
    net.stream.mockImplementation(async function* (taskId) {
      yield { type: "error", seq: 1, taskId, reason: "target_changed" };
    });
    for (const next of [start, other]) {
      view().select(next);
      await tick();
      expect(view().transcript?.reason).toBe("target_changed");
      expect(canCompose(view())).toBe(next.sessionId === "s1");
    }
    expect(net.post).toHaveBeenCalledTimes(65);
  });

  it("旧人工确认暂不可查，不拦截本机新发送的核实，也不准在核实结束前重复发送", async () => {
    const foreign = { ...machine, machineId: "m2" };
    net.list.mockResolvedValue([machine, foreign]);
    const saved = { ...start, pendingTaskIds: ["old"] };
    net.get.mockRejectedValueOnce(rejected(10003));
    const { view, refresh } = open(saved);
    await tick();
    expect(view().status).toBe("inspect");
    const stale = view().acknowledge;
    net.list.mockResolvedValue([machine, { ...foreign, online: false, harnesses: [] }]);
    await refresh();
    view().setDraft("问题");
    expect(canSend(view())).toBe(true);
    net.post.mockRejectedValueOnce(Error("ack lost"));
    net.get.mockRejectedValueOnce(Error("unknown")).mockRejectedValueOnce(Error("unknown"));
    await expect(view().submit(send)).rejects.toThrow("unknown");
    expect(view().status).toBe("verifying");
    stale();
    await refresh();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["old", "r1", "r1"]);
    expect(view().status).toBe("verifying");
    expect(canSend(view())).toBe(false);
    await expect(view().submit({ ...send, taskId: "repeat" })).rejects.toThrow();
    await refresh();
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["old", "r1", "r1", "r1"]);
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(view().draft).toBe("");
    expect(snapshot().pendingTaskIds).toEqual(["old"]);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("旧人工确认改属另一台机器，旧按钮不能确认当前新任务", async () => {
    const foreign = { ...machine, machineId: "m2" };
    net.list.mockResolvedValue([machine, foreign]);
    net.get.mockRejectedValue(rejected(10003));
    const saved = { ...start, pendingTaskIds: ["old"] };
    const { view, refresh } = open(saved);
    await tick();
    const stale = view().acknowledge;
    net.list.mockResolvedValue([
      machine,
      { ...foreign, activeTasks: [{ ...task, machineId: "m2", taskId: "old" }] },
    ]);
    await refresh();
    expect(snapshot().pendingMachines).toEqual({ old: "m2" });
    view().setDraft("问题");
    expect(canSend(view())).toBe(true);
    net.post.mockRejectedValueOnce(Error("lost"));
    await expect(view().submit(send)).rejects.toThrow();
    expect(view().status).toBe("inspect");
    stale();
    expect(snapshot().pendingTaskIds).toEqual(["old", "r1"]);
    view().acknowledge();
    await tick();
    expect(snapshot().pendingTaskIds).toEqual(["old"]);
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["old", "r1"]);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("上线但清单暂缺，清单恢复后仍等 latest 完成才允许发送", async () => {
    const { view, refresh } = open(start);
    await tick();
    view().setDraft("原稿");
    net.list
      .mockResolvedValueOnce([offline])
      .mockResolvedValueOnce([{ ...machine, harnesses: [] }]);
    await refresh();
    await refresh();
    const latest = Promise.withResolvers<AgentTaskSummary | null>();
    net.latest.mockReturnValueOnce(latest.promise);
    const checking = refresh();
    await tick();
    expect(net.latest).toHaveBeenCalledTimes(2);
    expect(canSend(view())).toBe(false);
    await expect(view().submit(send)).rejects.toThrow();
    latest.resolve(null);
    await checking;
    expect(canSend(view())).toBe(true);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("旧存储只有未决 ID，另一台离线时不试探归属、不阻塞新设备，全部上线才核实", async () => {
    const m2 = { ...machine, machineId: "m2" };
    const saved = { ...start, machineId: "m2", pendingTaskIds: ["op"] };
    net.list.mockResolvedValue([offline, m2]);
    net.get.mockRejectedValue(rejected(10009));
    const { view, refresh } = open(saved);
    await tick();
    await refresh();
    expect(net.get).not.toHaveBeenCalled();
    expect(snapshot().pendingTaskIds).toEqual(["op"]);
    view().setDraft("M2 草稿");
    expect(canSend(view())).toBe(true);
    net.list.mockResolvedValue([machine, m2]);
    net.get.mockResolvedValue({ ...task, action: "rename", taskId: "op", state: "succeeded" });
    await refresh();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["op"]);
    expect(snapshot().pendingTaskIds).toBeUndefined();
    expect(net.post).not.toHaveBeenCalled();
  });

  it("合并旧版独立 ID 和带设备的定位后，跨页切换不抹掉归属，也不查另一台的任务", async () => {
    const m2 = { ...machine, machineId: "m2" };
    net.list.mockResolvedValue([machine, m2]);
    localStorage.setItem("aris.agent.pending.v1.7.op", "op");
    const saved = {
      ...start,
      machineId: "m2",
      pendingTaskIds: ["op"],
      pendingMachines: { op: "m1" },
    };
    const first = open(saved);
    await tick();
    expect(snapshot()).toEqual(saved);
    first.view().select({ ...other, machineId: "m2" });
    await tick();
    first.stop();
    const next = open();
    await tick();
    expect(net.get).not.toHaveBeenCalled();
    expect(snapshot().pendingMachines).toEqual({ op: "m1" });
    net.get.mockResolvedValueOnce({ ...task, taskId: "op", action: "rename", state: "succeeded" });
    next.view().select(start);
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["op"]);
    expect([...net.storage.keys()]).toEqual([key]);
  });

  it("旧版活动摘要可证明原机器；仅在该机器上按原 ID 查证", async () => {
    const m2 = { ...machine, machineId: "m2" };
    const saved = { ...start, machineId: "m2", pendingTaskIds: ["r1"] };
    net.list.mockResolvedValue([{ ...machine, activeTasks: [task] }, m2]);
    const { view } = open(saved);
    await tick();
    expect(net.get).not.toHaveBeenCalled();
    expect(snapshot().pendingMachines).toEqual({ r1: "m1" });
    view().select(start);
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["r1"]);
    expect(snapshot().pendingTaskIds).toBeUndefined();
    expect(net.post).not.toHaveBeenCalled();
  });

  it("新写入的待核实任务在当前设备也持久化准确归属，不保存设置或正文", async () => {
    net.page.mockResolvedValue(withModels);
    const { view } = open(start);
    await tick();
    view().setModelChoice(choice);
    net.post.mockRejectedValueOnce(Error("lost"));
    net.get.mockRejectedValueOnce(Error("lost"));
    await expect(view().submit({ ...send, ...choice })).rejects.toThrow();
    expect(snapshot()).toEqual({
      ...selection,
      pendingTaskIds: ["r1"],
      pendingMachines: { r1: "m1" },
    });
  });

  it("Web 任务仍在回放期，离线新增本机消息只在核对 latest 后回读一次", async () => {
    publish("c1", native);
    const done = { ...task, state: "succeeded", lastSeq: 5 } as const;
    net.latest.mockResolvedValue(done);
    let text = "原先落盘";
    net.stream.mockImplementation(async function* (taskId) {
      if (taskId === "r1") {
        yield* events;
        return;
      }
      yield {
        taskId,
        type: "history",
        seq: 1,
        before: null,
        messages: [{ messageId: "h", role: "user", text, createdAt: time }],
      };
      yield { taskId, type: "done", seq: 2, sessionId: "s1" };
    });
    const { view, refresh } = open(selection);
    await tick();
    expect(view().transcript?.history[0].text).toBe("原先落盘");
    net.list.mockResolvedValueOnce([offline]);
    await refresh();
    text = "离线时本机新增";
    publish("c2", native);
    const latest = Promise.withResolvers<AgentTaskSummary>();
    net.latest.mockReturnValueOnce(latest.promise);
    const resuming = refresh();
    await tick();
    expect(view().busy).toBe(true);
    expect(net.post).toHaveBeenCalledTimes(1);
    latest.resolve(done);
    await resuming;
    await tick();
    await refresh();
    expect(view().transcript?.history[0].text).toBe(text);
    expect(snapshot()).toEqual(selection);
    expect(net.post.mock.calls.map(([i]) => i.action)).toEqual(["history", "history"]);
    expect(net.stream.mock.calls.filter(([id]) => id === "r1")).toHaveLength(1);
  });

  it("归档另一行后行消失且查无任务，重开仍只核对原 ID，不占用当前会话", async () => {
    const first = open(start);
    await tick();
    first.view().setDraft("不能保存的正文");
    net.get.mockRejectedValueOnce(Error("lost")).mockRejectedValue(rejected(10003));
    const archive = { ...other, action: "archive", taskId: "original" } as const;
    const lost = expect(first.view().submit(archive)).rejects.toThrow("lost");
    await tick(1000);
    await lost;
    publish("c2", { ...catalog, sessions: [catalog.sessions[0]] });
    await first.refresh();
    await tick();
    const inspect = () => [...(first.view().rowIssues?.values() ?? [])][0]?.archive;
    expect(inspect()?.taskId).toBe("original");
    const stale = inspect()!.acknowledge;
    expect(canSend(first.view())).toBe(true);
    first.stop();
    const pendingKey = "aris.agent.pending.v1.7.original";
    expect(JSON.parse(localStorage.getItem(pendingKey)!)).toStrictEqual(archive);
    const { view, refresh } = open();
    await tick();
    await refresh();
    await tick();
    stale();
    expect(view().selection).toEqual(start);
    expect(view().busy).toBe(false);
    expect(canSubmit(view(), send)).toBe(true);
    expect(localStorage.getItem(pendingKey)).not.toBeNull();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(Array(4).fill("original"));
    expect(net.post).toHaveBeenCalledTimes(1);
    const check = [...view().rowIssues!.values()][0].archive!;
    expect(check.taskId).toBe("original");
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.get.mockReturnValueOnce(late.promise);
    await refresh();
    check.acknowledge();
    late.reject(rejected(10003));
    await tick();
    await refresh();
    expect(localStorage.getItem(pendingKey)).toBeNull();
    expect(view().rowIssues?.size).toBe(0);
    expect(view().selection).toEqual(start);
    expect(net.get).toHaveBeenCalledTimes(5);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it.each(["旧流成功", "旧流报错", "补查旧回执"])(
    "纯原生会话在线换版，%s 不能覆盖或阻断新版本",
    async (mode) => {
      const next = (updatedAt: string) => ({
        ...native,
        sessions: [{ ...native.sessions[0], updatedAt }, native.sessions[1]],
      });
      const late = Promise.withResolvers<void>();
      const fresh = Promise.withResolvers<void>();
      net.page.mockResolvedValue(native);
      net.stream.mockImplementation(async function* (taskId) {
        const index = net.post.mock.calls.findIndex(([input]) => input.taskId === taskId);
        const text = ["旧历史", "迟到历史", "新历史"][index];
        if (text === "迟到历史") {
          await late.promise;
          if (mode === "旧流报错") {
            yield { taskId, type: "error", seq: 1, reason: "native_error" };
            return;
          }
        }
        if (text === "新历史") await fresh.promise;
        yield {
          taskId,
          type: "history",
          seq: 1,
          before: null,
          messages: [{ messageId: "h", role: "assistant", text, createdAt: time }],
        };
        yield { taskId, type: "done", seq: 2, sessionId: "s1" };
      });
      const { view, refresh } = open(start);
      await tick();
      view().setDraft("草稿");
      expect(view().transcript?.history[0].text).toBe("旧历史");
      if (mode === "补查旧回执") {
        net.post.mockRejectedValueOnce(Error("timeout"));
        net.get.mockRejectedValueOnce(Error("timeout"));
      }
      publish("c2", next("2026-12-23T15:00:02Z"));
      await refresh();
      await tick();
      expect(net.post).toHaveBeenCalledTimes(2);
      const c2 = net.post.mock.calls[1][0].taskId;
      if (mode === "补查旧回执") expect(view().status).toBe("verifying");
      net.get.mockResolvedValue({
        ...task,
        taskId: c2,
        action: "history",
        state: mode === "补查旧回执" ? "succeeded" : "running",
        lastSeq: mode === "补查旧回执" ? 2 : 0,
      });
      publish("c3", next("2026-12-23T15:00:03Z"));
      await refresh();
      late.resolve();
      await tick();
      expect(view().transcript?.history[0].text).toBe("旧历史");
      if (mode === "补查旧回执") {
        expect(net.get.mock.calls.map(([id]) => id)).toEqual([c2, c2]);
        expect(net.stream.mock.calls.some(([id]) => id === c2)).toBe(false);
      }
      expect(net.post).toHaveBeenCalledTimes(3);
      fresh.resolve();
      await tick();
      await refresh();
      expect(view().transcript?.history[0].text).toBe("新历史");
      expect(view().draft).toBe("草稿");
      expect(snapshot()).toEqual(start);
      expect(net.post.mock.calls.map(([input]) => input.action)).toEqual([
        "history",
        "history",
        "history",
      ]);
    },
  );

  it.each(["保持在线", "离线重连"])(
    "纯原生会话%s后仅一次回读新历史，其他行更新不重读",
    async (mode) => {
      net.page.mockResolvedValue(native);
      let text = "旧历史";
      net.stream.mockImplementation(async function* (taskId) {
        yield {
          taskId,
          type: "history",
          seq: 1,
          before: null,
          messages: [{ messageId: "h", role: "assistant", text, createdAt: time }],
        };
        yield { taskId, type: "done", seq: 2, sessionId: "s1" };
      });
      const { view, refresh } = open(start);
      await tick();
      if (mode === "离线重连") {
        net.list.mockResolvedValueOnce([offline]);
        await refresh();
      }
      expect(view().transcript?.history[0].text).toBe("旧历史");
      text = "本机新历史";
      const updatedAt = "2026-12-23T15:00:02Z";
      const changed =
        mode === "保持在线" ? { ...native.sessions[0], updatedAt } : native.sessions[0];
      publish("c2", { ...native, sessions: [changed, native.sessions[1]] });
      await refresh();
      await tick();
      expect(view().transcript?.history[0].text).toBe(text);
      await refresh();
      publish("c3", { ...native, sessions: [changed, { ...native.sessions[1], updatedAt }] });
      await refresh();
      await tick();
      expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
    },
  );

  it.each([1, 2])("v2 草稿遇到无枚举的 v%i，只在确知支持时下发显式跟随", async (version) => {
    net.page.mockResolvedValue(withModels);
    const { view, refresh } = open(start);
    await tick();
    view().setDraft("问题");
    view().setModelChoice(choice);
    publish("c2", catalog, version === 2 ? 2 : undefined);
    await refresh();
    expect(canSend(view())).toBe(false);
    view().setModelChoice({ followNative: true });
    expect(canSend(view())).toBe(true);
    await view().submit(
      buildTask(view().selection, { action: "send", text: "问题" }, "r1", view().modelChoice),
    );
    expect(net.post.mock.calls[0][0]).toStrictEqual(
      version === 2 ? { ...send, followNative: true } : send,
    );
  });
});

describe("原生会话选模", () => {
  const choice = { modelKey: "b", effort: "high" };
  it("从 A 切到 B，在途不可改，成功改派 C 也不改变下一轮偏好", async () => {
    net.page.mockResolvedValue(withModels);
    const { view } = open(selection);
    await tick();
    expect(view().modelChoice).toEqual({ modelKey: "a", effort: "low" });
    view().setModelChoice(choice);
    view().setDraft("问题");
    expect(canSend(view())).toBe(true);
    expect(view().catalog?.sessions[0].modelKey).toBe("a");
    await expect(view().submit(send)).rejects.toThrow();
    net.stream.mockImplementationOnce(async function* () {
      yield* events.slice(0, 4);
      yield { taskId: "r1", seq: 5, type: "done", sessionId: "s1", routedModel: "C" };
    });
    const submit = () =>
      view().submit(
        buildTask(view().selection, { action: "send", text: "问题" }, "r1", view().modelChoice),
      );
    const pending = submit();
    view().setModelChoice({ followNative: true });
    await pending;
    expect(view().transcript?.route).toMatchObject({ modelKey: "b", routedModel: "C" });
    expect(view().modelChoice).toEqual(choice);
    await view().submit(
      buildTask(view().selection, { action: "send", text: "下一轮" }, "r2", view().modelChoice),
    );
    expect(net.post.mock.calls.map(([input]) => input)).toEqual([
      { ...send, ...choice },
      { ...send, taskId: "r2", text: "下一轮", ...choice },
    ]);
    expect(snapshot()).toEqual({ ...selection, taskId: "r2" });
  });

  it("同名目标跨设备、工具、会话隔离；旧草稿回调不污染新目标，退出清空", async () => {
    const full = {
      ...machine,
      harnesses: [...machine.harnesses, { ...machine.harnesses[0], harness: "pi" as const }],
    };
    net.list.mockResolvedValue([full, { ...full, machineId: "m2" }]);
    net.page.mockResolvedValue(withModels);
    const { view } = open(selection);
    await tick();
    view().setModelChoice(choice);
    const old = view();
    for (const next of [
      { ...selection, machineId: "m2" },
      { ...selection, harness: "pi" as const },
      other,
    ]) {
      view().select(next);
      await tick();
      old.setModelChoice(choice);
      old.setDraft("旧目标输入");
      expect(view().draft).toBe("");
      expect(view().modelChoice).toEqual(
        next.sessionId === "s1" ? { modelKey: "a", effort: "low" } : undefined,
      );
    }
    view().select(selection);
    await tick();
    expect(view().modelChoice).toEqual(choice);
    clearAgentSelection(7);
    expect(view().modelChoice).toBeUndefined();
  });

  it("生成因撤档失败，刷新到新清单后可以重新选择；失败没有改写会话偏好", async () => {
    net.page.mockResolvedValue(withModels);
    const { view } = open({ ...target, taskId: null });
    await tick();
    view().setModelChoice(choice);
    net.list.mockResolvedValue([
      { ...machine, harnesses: [{ ...machine.harnesses[0], catalogId: "c2" }] },
    ]);
    net.page.mockResolvedValue({
      ...withModels,
      catalogId: "c2",
      models: [models[0], { ...models[1], efforts: ["low"] }],
    });
    net.stream.mockImplementationOnce(async function* () {
      yield { taskId: "r1", type: "error", seq: 1, reason: "target_changed" };
    });
    await expect(view().submit({ ...send, ...choice })).rejects.toThrow("target_changed");
    expect(view().catalog?.sessions[0].modelKey).toBe("a");
    expect(view().modelIssue).toBe("unavailable_effort");
    expect(view().draft).toBe(send.text);
    expect(canSend(view())).toBe(false);
    view().setModelChoice({ modelKey: "b", effort: "low" });
    expect(canSend(view())).toBe(true);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("跨标签身份待重验时隐藏本账号的模型草稿，复核后只恢复本页草稿", async () => {
    net.page.mockResolvedValue(withModels);
    localStorage.setItem(key, JSON.stringify({ ...target, taskId: null }));
    const session = createAgentSession(7);
    const view = session.getSnapshot;
    const stop = session.subscribe(() => {});
    await tick();
    view().setDraft("本页草稿");
    view().setModelChoice(choice);
    const stale = view();
    localStorage.setItem("access_token", "new");
    window.dispatchEvent(
      Object.assign(new Event("storage"), { key: "access_token", newValue: "new" }),
    );
    expect(view().catalog).toBeNull();
    expect(view().modelChoice).toBeUndefined();
    expect(view().draft).toBe("");
    stop();
    localStorage.setItem(key, JSON.stringify(other));
    stops.push(session.subscribe(() => {}, getSessionVersion()));
    await tick();
    stale.setModelChoice({ modelKey: "c" });
    stale.setDraft("过期回调");
    expect(view().selection.sessionId).toBe("s1");
    expect(view().modelChoice).toEqual(choice);
    expect(view().draft).toBe("本页草稿");
  });

  it("已有会话无可靠设置不能默认提交，明确跟随才能发送；空白新建和旧设备仍可用", async () => {
    net.page.mockResolvedValue(withModels);
    const { view } = open(other);
    await tick();
    view().setDraft("问题");
    expect(canSend(view())).toBe(false);
    await expect(view().submit({ ...send, sessionId: "s2" })).rejects.toThrow();
    view().setModelChoice({ followNative: true });
    expect(canSend(view())).toBe(true);
    expect(canSubmit(view(), { ...send, sessionId: "s2", followNative: true })).toBe(true);
    view().select({ ...directory, sessionId: null, taskId: null });
    await tick();
    view().setDraft("新会话");
    expect(canSend(view())).toBe(true);
    expect(view().modelChoice).toBeUndefined();
    expect(net.post).not.toHaveBeenCalled();
  });

  it("首建绑定传递选择，不传给下一次新建；下架档位保留草稿并禁止发送", async () => {
    net.page.mockResolvedValue(withModels);
    const fresh = { ...directory, sessionId: null, taskId: null };
    const { view, refresh } = open(fresh);
    await tick();
    view().setModelChoice(choice);
    net.stream.mockImplementationOnce(async function* () {
      yield { taskId: "r1", seq: 1, type: "bound", sessionId: "s1" };
      yield { taskId: "r1", seq: 2, type: "done", sessionId: "s1" };
    });
    await view().submit({ ...directory, action: "create", text: "ask", taskId: "r1", ...choice });
    expect(view().modelChoice).toEqual(choice);
    view().setDraft("再问");
    net.list.mockResolvedValue([
      { ...machine, harnesses: [{ ...machine.harnesses[0], catalogId: "c2" }] },
    ]);
    net.page.mockResolvedValue({
      ...withModels,
      catalogId: "c2",
      models: [{ ...models[1], efforts: ["low"] }],
    });
    net.latest.mockResolvedValue({ ...task, action: "create", state: "succeeded", lastSeq: 2 });
    await refresh();
    expect(view().modelChoice).toEqual(choice);
    expect(view().modelIssue).toBe("unavailable_effort");
    expect(canSend(view())).toBe(false);
    await expect(view().submit({ ...send, ...choice })).rejects.toThrow();
    expect(view().draft).toBe("再问");
    view().select(fresh);
    await tick();
    expect(view().modelChoice).toBeUndefined();
    expect(net.post).toHaveBeenCalledTimes(1);
  });
});

it("跨页刷新撤回档位后，迟到的选择回调不能通过旧目录恢复发送", async () => {
  net.page.mockResolvedValue(withModels);
  const { view, refresh } = open({ ...target, taskId: null });
  await tick();
  view().setDraft("草稿");
  view().setModelChoice({ modelKey: "b", effort: "high" });
  const late = view().setModelChoice;
  net.list.mockResolvedValue([
    { ...machine, harnesses: [{ ...machine.harnesses[0], catalogId: "c2" }] },
  ]);
  net.page.mockResolvedValue({
    ...withModels,
    catalogId: "c2",
    models: [models[0], { ...models[1], efforts: ["low"] }],
  });
  await refresh();
  expect(canSend(view())).toBe(false);
  late({ modelKey: "b", effort: "high" });
  expect(canSend(view())).toBe(false);
  await expect(view().submit({ ...send, modelKey: "b", effort: "high" })).rejects.toThrow();
  expect(net.post).not.toHaveBeenCalled();
});

describe("设备在线边界", () => {
  it("重连加载清单时保留本次输入，旧读者不能改稿，也不能提前发送", async () => {
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("start");
    const stale = view().setDraft;
    net.list.mockResolvedValueOnce([offline]);
    await refresh();
    const page = Promise.withResolvers<AgentCatalogPage>();
    net.page.mockReturnValueOnce(page.promise);
    const loading = refresh();
    await tick();
    expect(view().machines[0].online).toBe(true);
    expect(view()).toMatchObject({ busy: true, catalogStatus: "loading" });
    view().setDraft("start + typed");
    stale("旧回调");
    expect(view().draft).toBe("start + typed");
    expect(canSend(view())).toBe(false);
    page.resolve(catalog);
    await loading;
    stale("旧回调");
    expect(view().draft).toBe("start + typed");
    expect(canSend(view())).toBe(true);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("重连核实原任务期间不开放发送，清单内已消失的会话不查最新生成", async () => {
    const latest = Promise.withResolvers<AgentTaskSummary | null>();
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("草稿");
    net.list.mockResolvedValue([offline]);
    await refresh();
    net.latest.mockReturnValueOnce(latest.promise);
    net.list.mockResolvedValue([machine]);
    const check = refresh();
    await tick();
    expect(canSend(view())).toBe(false);
    latest.resolve(null);
    await check;
    expect(canSend(view())).toBe(true);
    net.list.mockResolvedValue([offline]);
    await refresh();
    net.list.mockResolvedValue([machine]);
    net.page.mockResolvedValue({ ...catalog, sessions: [] });
    await refresh();
    expect(net.latest).toHaveBeenCalledTimes(2);
    expect(canSend(view())).toBe(false);
  });

  it("另一个会话的未决核对返回 10009 也要即时冻结当前窗口", async () => {
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    net.post.mockRejectedValueOnce(Error("no receipt"));
    net.get.mockRejectedValueOnce(Error("network"));
    await expect(view().submit({ ...other, taskId: "op", action: "archive" })).rejects.toThrow();
    net.get.mockRejectedValueOnce(rejected(10009));
    net.list.mockResolvedValueOnce([machine]).mockResolvedValue([offline]);
    await refresh();
    await tick();
    expect(view().status).toBe("offline");
    expect(canSubmit(view(), send)).toBe(false);
  });

  it("与机器清单同时中断的流不能绕过在线核实而发起内容重试", async () => {
    net.list
      .mockResolvedValueOnce([{ ...machine, activeTasks: [task] }])
      .mockRejectedValue(Error("timeout"));
    net.stream.mockImplementationOnce(async function* () {
      yield* events.slice(0, 3);
    });
    const { view } = open(selection);
    await tick(10_000);
    expect(net.get).not.toHaveBeenCalled();
    expect(net.stream).toHaveBeenCalledTimes(1);
    expect(view().transcript?.lastAppliedSeq).toBe(3);
    expect(canSubmit(view(), send)).toBe(false);
  });

  it("离线冻结已收内容、取消流并忽略迟到帧，上线重验清单后按原序号恢复", async () => {
    const tail = Promise.withResolvers<void>();
    net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [task] }]);
    net.stream.mockImplementationOnce(async function* () {
      yield* events.slice(0, 3);
      await tail.promise;
      yield { ...events[3], type: "delta", messageId: "a1", text: "过期" };
      yield events[4];
    });
    const { view, refresh } = open(selection);
    await tick();
    const partial = view().transcript;
    net.list.mockResolvedValue([offline]);
    await refresh();
    tail.resolve();
    await tick(60_000);
    expect(net.stream.mock.calls[0][2].aborted).toBe(true);
    expect(view().status).toBe("offline");
    expect(view().transcript).toBe(partial);
    expect(partial?.lastAppliedSeq).toBe(3);
    expect(view().catalog?.catalogId).toBe("c1");
    expect(net.get).not.toHaveBeenCalled();
    expect(canSubmit(view(), send)).toBe(false);
    net.list.mockResolvedValue([machine]);
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    await refresh();
    await tick();
    expect(net.page.mock.invocationCallOrder[1]).toBeLessThan(
      net.latest.mock.invocationCallOrder[0],
    );
    expect(net.stream.mock.calls.map(([id, after]) => [id, after])).toEqual([
      ["r1", 0],
      ["r1", 3],
    ]);
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(net.post).not.toHaveBeenCalled();
  });

  it.each(["latest", "pending", "stream", "post"])(
    "%s 返回 10009 时核对机器，无自动重试风暴",
    async (mode) => {
      net.list.mockResolvedValueOnce([machine]).mockResolvedValue([offline]);
      if (mode === "latest") net.latest.mockRejectedValueOnce(rejected(10009));
      if (mode === "pending") net.get.mockRejectedValueOnce(rejected(10009));
      if (mode === "stream") {
        net.latest.mockResolvedValueOnce(task);
        net.stream.mockImplementationOnce(async function* () {
          yield events[0];
          throw rejected(10009);
        });
      }
      const saved = { ...selection, ...(mode === "pending" && { pendingTaskIds: ["r1"] }) };
      const { view } = open(saved);
      await tick();
      if (mode === "post") {
        net.post.mockRejectedValueOnce(rejected(10009));
        await expect(view().submit(send)).rejects.toThrow();
      }
      await tick(90_000);
      expect(view().status).toBe("offline");
      expect(net.get).toHaveBeenCalledTimes(mode === "pending" ? 1 : 0);
      expect(net.post).toHaveBeenCalledTimes(mode === "post" ? 1 : 0);
      expect(net.stream).toHaveBeenCalledTimes(mode === "stream" ? 1 : 0);
    },
  );

  it("未决发送的迟到回执不清草稿；切在线设备并刷新不读离线任务，再连只核实原 ID", async () => {
    const ack = Promise.withResolvers<AgentTaskSummary>();
    const m2 = { ...machine, machineId: "m2" };
    const { view, refresh, stop } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("问题");
    net.post.mockReturnValueOnce(ack.promise);
    const sent = view()
      .submit(send)
      .catch(() => {});
    net.list.mockResolvedValue([offline, m2]);
    await refresh();
    ack.resolve(task);
    await sent;
    expect(net.post.mock.calls[0][1].aborted).toBe(true);
    expect(view().draft).toBe("问题");
    expect(snapshot().pendingTaskIds).toEqual(["r1"]);
    view().select({ ...target, machineId: "m2", taskId: null });
    await tick();
    expect(canSubmit(view(), { ...send, machineId: "m2" })).toBe(true);
    stop();
    const reopened = open();
    await tick();
    expect(net.get).not.toHaveBeenCalled();
    net.list.mockResolvedValue([machine, m2]);
    await reopened.refresh();
    reopened.view().select(selection);
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["r1"]);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("重连时上一轮回放已过期，当次就重读本机历史，不留空窗口等待下一轮刷新", async () => {
    net.page.mockResolvedValue(native);
    net.latest.mockResolvedValueOnce({ ...task, state: "succeeded", lastSeq: 5 });
    net.stream
      .mockImplementationOnce(async function* () {
        yield* events;
      })
      .mockImplementation(async function* (taskId) {
        yield {
          type: "history",
          taskId,
          seq: 1,
          messages: [{ role: "assistant", text: "原生记录", messageId: "h", createdAt: time }],
          before: null,
        };
        yield { type: "done", taskId, seq: 2, sessionId: "s1" };
      });
    const { view, refresh } = open(selection);
    await tick();
    expect(view().transcript?.history[0].text).toBe("原生记录");
    net.list.mockResolvedValueOnce([offline]);
    await refresh();
    await refresh();
    await tick();
    expect(net.post.mock.calls.map(([i]) => i.action)).toEqual(["history", "history"]);
    expect(view().transcript?.history[0].text).toBe("原生记录");
    expect(view().selection.taskId).toBeNull();
  });

  it("自动历史回读中掉线，迟到的原生快照不能替换当前终态", async () => {
    const tail = Promise.withResolvers<void>();
    net.page.mockResolvedValue(native);
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    net.stream
      .mockImplementationOnce(async function* () {
        yield* events;
      })
      .mockImplementationOnce(async function* (taskId) {
        yield { taskId, type: "history", seq: 1, messages: [], before: null };
        await tail.promise;
        yield { taskId, type: "done", seq: 2, sessionId: "s1" };
      });
    const { view, refresh } = open(selection);
    await tick();
    const prior = view().transcript;
    net.list.mockResolvedValue([offline]);
    await refresh();
    tail.resolve();
    await tick();
    expect(net.stream.mock.calls[1][2].aborted).toBe(true);
    expect(view().transcript).toBe(prior);
    expect(view().status).toBe("offline");
    expect(net.post.mock.calls.map(([i]) => i.action)).toEqual(["history"]);
  });
});

describe("agent recovery", () => {
  it("只复用同一任务仍在内存中的连续序号，重开和其他目标从零开始", () => {
    const memory = events.slice(0, 3).reduce(applyEvent, createTranscript(task));
    const input = { selection, activeTasks: [task], canReadHistory: false };
    expect(resolveReplay({ ...input, memory })).toMatchObject({ kind: "subscribe", after: 3 });
    expect(resolveReplay(input)).toMatchObject({ kind: "subscribe", after: 0 });
    expect(
      resolveReplay({ ...input, memory, activeTasks: [], latest: { ...task, taskId: "r2" } }),
    ).toMatchObject({ kind: "subscribe", task: { taskId: "r2" }, after: 0 });
    expect(
      resolveReplay({
        ...input,
        memory,
        activeTasks: [{ ...task, workspaceId: "w2" }],
        latest: null,
      }),
    ).toMatchObject({ kind: "readonly" });
    expect(resolveReplay({ ...input, pendingTaskId: "pending" })).toEqual({
      kind: "verify",
      taskId: "pending",
    });
  });

  it("用户未确认时不读存储也不发请求，坏数据不会变成目标", async () => {
    const read = vi.spyOn(localStorage, "getItem");
    open(undefined, 0);
    await tick();
    expect(read).not.toHaveBeenCalled();
    expect(net.list).not.toHaveBeenCalled();
    localStorage.setItem(key, JSON.stringify({ ...selection, machineId: null }));
    const { view } = open();
    await tick();
    expect(view().selection.sessionId).toBeNull();
    expect(net.latest).not.toHaveBeenCalled();
  });

  it("按完整目标隔离草稿，持久化只写定位字段，卸载保留选择", async () => {
    const { view, stop } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("草稿");
    view().select(other);
    expect(view().draft).toBe("");
    view().setDraft("另一个");
    const input = { ...target, taskId: null, text: "正文", deviceToken: "密钥", path: "/private" };
    view().select(input);
    await tick();
    expect(view().draft).toBe("草稿");
    stop();
    expect(snapshot()).toEqual({ ...target, taskId: null });
  });

  it.each(["archive", "rename"] as const)(
    "另一标签页切换并完成自己的任务后，重开仍按原 ID 核对未决 %s",
    async (action) => {
      const first = open({ ...target, taskId: null });
      const second = open();
      await tick();
      net.post.mockRejectedValueOnce(Error("offline"));
      net.get.mockRejectedValueOnce(Error("offline"));
      const input =
        action === "rename"
          ? { ...target, action, taskId: "op", title: "待核实的新标题" }
          : { ...target, action, taskId: "op" };
      await expect(first.view().submit(input)).rejects.toThrow();
      second.view().select(other);
      await tick();
      net.stream.mockImplementationOnce(async function* (taskId) {
        yield { taskId, type: "done", seq: 1, sessionId: "s2" };
      });
      await second.view().submit({ ...other, action: "rename", taskId: "op2", title: "另一个" });
      first.stop();
      second.stop();
      expect(JSON.stringify([...net.storage])).not.toMatch(/新标题|另一个|private/);
      net.get.mockResolvedValueOnce({ ...task, action, taskId: "op", state: "succeeded" });
      const reopened = open();
      await tick();
      expect(reopened.view().selection).toEqual(other);
      expect(net.get.mock.calls.map(([id]) => id)).toEqual(["op", "op"]);
      expect(net.post).toHaveBeenCalledTimes(2);
      expect([...net.storage.keys()]).toEqual([key]);
    },
  );

  it("旧定位的待核实 ID 单独保存，退出清掉本账号的全部任务但不影响别的账号", async () => {
    const saved = { ...target, taskId: null, pendingTaskIds: ["op", "op", "/path", 42] };
    net.get.mockRejectedValue(Error("offline"));
    const first = open(saved);
    localStorage.setItem(
      "aris.agent.selection.v1.8",
      JSON.stringify({ ...saved, pendingTaskIds: ["other"] }),
    );
    open(undefined, 8);
    await tick();
    expect(net.storage.size).toBe(4);
    expect(JSON.parse(localStorage.getItem(key)!)).toEqual({ ...target, taskId: null });
    expect(JSON.stringify([...net.storage])).not.toMatch(/path|42/);
    clearAgentSelection(7);
    expect(first.view().selection.machineId).toBeNull();
    expect(net.storage.size).toBe(2);
    open();
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["op", "other"]);
    clearAgentSelection(8);
    expect(net.storage.size).toBe(0);
  });

  it("同账号续期不从另一页恢复选择，旧读者停止，当前草稿和未决操作仍可核对", async () => {
    const local = { ...target, taskId: null };
    localStorage.setItem(key, JSON.stringify(local));
    const session = createAgentSession(7);
    const stop = session.subscribe(() => {}, getSessionVersion());
    const second = open();
    await tick();
    const view = session.getSnapshot;
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValueOnce(Error("offline"));
    await expect(view().submit(send)).rejects.toThrow();
    view().setDraft("下一条");
    second.view().select(other);
    await tick();
    localStorage.setItem("access_token", "renewed");
    window.dispatchEvent(
      Object.assign(new Event("storage"), { key: "access_token", newValue: "renewed" }),
    );
    expect(net.post.mock.calls[0][1].aborted).toBe(true);
    stop();
    stops.push(session.subscribe(() => {}, getSessionVersion()));
    await tick();
    expect(view().selection).toEqual(selection);
    expect(view().draft).toBe("下一条");
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["r1", "r1"]);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("离线不读取，在线核实另一浏览器完成的新任务，latest 为空时不回退旧任务", async () => {
    net.list.mockResolvedValueOnce([{ ...machine, online: false }]);
    net.latest.mockResolvedValueOnce({ ...task, taskId: "r2", state: "succeeded", lastSeq: 5 });
    const { view, refresh, stop } = open(selection);
    await tick();
    expect(view().status).toBe("offline");
    for (const request of [net.get, net.page, net.latest, net.post, net.stream])
      expect(request).not.toHaveBeenCalled();
    await refresh();
    await tick();
    expect(net.stream).toHaveBeenCalledWith("r2", 0, expect.any(AbortSignal), expect.any(Function));
    expect(view().transcript?.assistants[0].text).toBe("回答");
    stop();
    const reopened = open();
    await tick();
    expect(reopened.view().transcript).toBeNull();
    expect(net.stream).toHaveBeenCalledTimes(1);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("发送前记原 ID，回执丢失只查一次原操作，合并重复点击，保留下一条草稿", async () => {
    let saved;
    net.post.mockImplementationOnce(async () => {
      saved = snapshot();
      throw Error("lost");
    });
    const { view } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("问题");
    const first = view().submit(send);
    const second = view().submit({ ...send, taskId: "r2" });
    view().setDraft("下一条");
    await Promise.all([first, second]);
    await tick();
    expect(saved).toEqual({ ...selection, pendingTaskIds: ["r1"], pendingMachines: { r1: "m1" } });
    expect(net.post).toHaveBeenCalledTimes(1);
    expect(net.get).toHaveBeenCalledWith("r1", expect.any(AbortSignal));
    expect(net.get.mock.invocationCallOrder[0]).toBeLessThan(
      net.stream.mock.invocationCallOrder[0],
    );
    expect(view().draft).toBe("下一条");
    expect(view().transcript?.terminal).toBe(true);
    expect(snapshot()).toEqual(selection);
  });

  it("明确拒绝保留原输入和生成定位，状态冲突后只跟随占用的生成任务", async () => {
    const { view } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("问题");
    net.post.mockRejectedValueOnce(rejected(10009));
    net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [{ ...task, taskId: "r2" }] }]);
    await expect(view().submit(send)).rejects.toThrow();
    await tick();
    expect(view().draft).toBe("问题");
    expect(net.stream).toHaveBeenCalledWith("r2", 0, expect.any(AbortSignal), expect.any(Function));
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("待核实的创建关页后先查在线清单再按 ID 查证，绑定后原位保存选择", async () => {
    const unbound = { ...directory, sessionId: null, taskId: "r1" };
    localStorage.setItem(key, JSON.stringify({ ...unbound, pendingTaskIds: ["r1"] }));
    net.get.mockResolvedValue({ ...task, action: "create", sessionId: undefined });
    net.stream.mockImplementation(async function* () {
      yield { taskId: "r1", seq: 1, type: "user", messageId: "u1", text: "问题", createdAt: time };
      yield { taskId: "r1", seq: 2, type: "bound", sessionId: "s1", title: "已绑定" };
      yield { taskId: "r1", seq: 3, type: "done", sessionId: "s1" };
    });
    const { view } = open();
    await tick();
    expect(net.page.mock.invocationCallOrder[0]).toBeLessThan(net.get.mock.invocationCallOrder[0]);
    expect(net.stream).toHaveBeenCalledWith("r1", 0, expect.any(AbortSignal), expect.any(Function));
    expect(view().selection).toEqual(selection);
    expect(snapshot()).toEqual(selection);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("未绑定的新建即使不在目录和活动列表也按原 ID 恢复", async () => {
    net.get.mockResolvedValue({ ...task, action: "create", sessionId: undefined });
    net.stream.mockImplementation(async function* () {
      yield { taskId: "r1", seq: 1, type: "error", reason: "native_error" };
    });
    const { view } = open({ ...directory, sessionId: null, taskId: "r1" });
    await tick();
    expect(net.get).toHaveBeenCalledWith("r1", expect.any(AbortSignal));
    expect(view().reason).toBe("native_error");
    expect(net.post).not.toHaveBeenCalled();
  });

  it.each(["确认", "仍无能力", "退出"])("新建遇到空能力时仅主动核对一次，%s", async (result) => {
    const { view } = open({ ...directory, sessionId: null, taskId: null });
    await tick();
    const temporary = { ...native.sessions[0], capabilities: [] };
    const report = (catalogId: string) => ({
      ...machine,
      harnesses: [{ ...machine.harnesses[0], catalogId }],
    });
    net.list.mockResolvedValueOnce([report("c2")]).mockResolvedValue([report("c3")]);
    net.page
      .mockResolvedValueOnce({ ...catalog, catalogId: "c2", sessions: [temporary] })
      .mockResolvedValue({
        ...catalog,
        catalogId: "c3",
        sessions: result === "确认" ? catalog.sessions : [temporary],
      });
    net.stream.mockImplementationOnce(async function* () {
      yield { taskId: "r1", seq: 1, type: "bound", sessionId: "s1" };
      yield { taskId: "r1", seq: 2, type: "user", messageId: "u1", text: "问题", createdAt: time };
      yield { taskId: "r1", seq: 3, type: "done", sessionId: "s1" };
    });
    const created = view().submit({ ...directory, taskId: "r1", action: "create", text: "问题" });
    await tick();
    expect(view().catalog?.catalogId).toBe("c2");
    expect(canSubmit(view(), send)).toBe(false);
    if (result === "退出") {
      const cancelled = expect(created).rejects.toMatchObject({ name: "AbortError" });
      clearAgentSelection(7);
      await tick(2000);
      await cancelled;
      expect(snapshot()).toBeNull();
      expect(net.list).toHaveBeenCalledTimes(2);
      return;
    }
    await tick(5000);
    await created;
    expect(canSubmit(view(), send)).toBe(result === "确认");
    expect(net.list).toHaveBeenCalledTimes(3);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("切走时中止旧读取，乱序结果无法覆盖目标，退出清空该账号定位与草稿", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.latest.mockReturnValueOnce(late.promise);
    localStorage.setItem("aris.agent.selection.v1.8", "other");
    const { view } = open(selection);
    await tick();
    const signal = net.latest.mock.calls[0][1];
    view().select(other);
    expect(signal.aborted).toBe(true);
    late.resolve(task);
    await tick();
    expect(view().selection.sessionId).toBe("s2");
    expect(net.stream).not.toHaveBeenCalled();
    view().setDraft("草稿");
    clearAgentSelection(7);
    expect(view().draft).toBe("");
    expect(snapshot()).toBeNull();
    expect(localStorage.getItem("aris.agent.selection.v1.8")).toBe("other");
  });

  it("退出后忽略在途提交，即使底层没有响应中止也不会写回存储", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.post.mockReturnValueOnce(late.promise);
    const { view } = open({ ...target, taskId: null });
    await tick();
    const pending = view()
      .submit(send)
      .catch(() => {});
    clearAgentSelection(7);
    late.resolve(task);
    await pending;
    expect(net.post.mock.calls[0][1].aborted).toBe(true);
    expect(net.stream).not.toHaveBeenCalled();
    expect(view().transcript).toBeNull();
    expect(snapshot()).toBeNull();
  });

  it("其他标签页退出时本页停止读取，旧视图不能继续发送", async () => {
    const { view } = open(selection);
    await tick();
    view().setDraft("草稿");
    const previous = view();
    localStorage.removeItem(key);
    window.dispatchEvent(Object.assign(new Event("storage"), { key, newValue: null }));
    expect(view().draft).toBe("");
    await expect(previous.submit(send)).rejects.toThrow();
    expect(net.post).not.toHaveBeenCalled();
  });

  it("回放过期立即重查清单，仍在线且可读才请求原生历史", async () => {
    net.page.mockResolvedValue(native);
    net.latest.mockResolvedValueOnce({ ...task, state: "succeeded", lastSeq: 5 });
    net.stream
      .mockImplementationOnce(async function* () {
        yield events[0];
        throw rejected(10003);
      })
      .mockImplementationOnce(async function* (taskId) {
        yield { type: "history", seq: 1, taskId, before: null, messages: [] };
        yield { type: "done", seq: 2, taskId, sessionId: "s1" };
      });
    const { view } = open(selection);
    await tick();
    expect(net.list.mock.invocationCallOrder[1]).toBeLessThan(net.post.mock.invocationCallOrder[0]);
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history"]);
    expect(view().selection.taskId).toBeNull();
    expect(view().transcript?.terminal).toBe(true);
  });

  it("生成中管理另一行不打断读者，同一行的不同操作不能共用成功回执", async () => {
    const gate = Promise.withResolvers<void>();
    net.list.mockResolvedValue([{ ...machine, activeTasks: [task] }]);
    net.stream.mockImplementation(async function* () {
      yield* events.slice(0, 3);
      await gate.promise;
      yield* events.slice(3);
    });
    net.get.mockResolvedValue({
      ...task,
      taskId: "op",
      action: "rename",
      sessionId: "s2",
      state: "succeeded",
      lastSeq: 1,
    });
    const { view } = open(selection);
    await tick();
    const signal = net.stream.mock.calls[0][2];
    const rename = view().submit({ ...other, action: "rename", taskId: "op", title: "新标题" });
    const archive = view()
      .submit({ ...other, action: "archive", taskId: "archive" })
      .then(
        () => true,
        () => false,
      );
    await tick(2000);
    await rename;
    expect(await archive).toBe(false);
    expect(net.post).toHaveBeenCalledTimes(1);
    expect(view().catalog?.sessions[1].title).toBe("新标题");
    expect(signal.aborted).toBe(false);
    gate.resolve();
    await tick();
    expect(view().transcript?.assistants[0].text).toBe("回答");
  });

  it("归档当前行收到 done 才移除记录和草稿，不切到其他会话", async () => {
    const { view } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("未发");
    const gate = Promise.withResolvers<void>();
    net.stream.mockImplementationOnce(async function* (taskId) {
      await gate.promise;
      yield { type: "done", seq: 1, taskId, sessionId: "s1" };
    });
    const request = view().submit({ ...selection, taskId: "op", action: "archive" });
    await tick();
    expect(view().selection.sessionId).toBe("s1");
    gate.resolve();
    await request;
    await tick();
    expect(view().draft).toBe("");
    expect(view().selection).toEqual({
      ...directory,
      workspaceId: null,
      sessionId: null,
      taskId: null,
    });
    expect(view().catalog?.sessions.map((s) => s.sessionId)).toEqual(["s2"]);
    expect(snapshot()).toEqual(view().selection);
  });

  it.each(["EOF", "gap"])("%s 后先查终态再续读，保留未读的尾段", async (kind) => {
    net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [task] }]);
    net.stream.mockImplementationOnce(async function* () {
      yield* events.slice(0, 3);
      if (kind === "gap") yield events[4];
    });
    net.get.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    const { view } = open(selection);
    await tick();
    expect(view().transcript?.lastAppliedSeq).toBe(3);
    expect(view().transcript?.terminal).toBe(false);
    await tick(1800);
    expect(net.stream.mock.calls.map(([id, after]) => [id, after])).toEqual([
      ["r1", 0],
      ["r1", 3],
    ]);
    expect(net.get.mock.invocationCallOrder[0]).toBeLessThan(
      net.stream.mock.invocationCallOrder[1],
    );
    expect(view().transcript?.assistants).toEqual([{ messageId: "a1", text: "回答" }]);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("重连目录失败至暂停时显示目录请求编号而不是上次流编号", async () => {
    const id = "22222222-2222-4222-9222-222222222222";
    net.list
      .mockResolvedValueOnce([{ ...machine, activeTasks: [task] }])
      .mockRejectedValue(new ApiError(503, "", id));
    net.stream.mockImplementationOnce(async function* () {
      yield* [];
      throw new ApiError(503, "", "11111111-1111-4111-8111-111111111111");
    });
    const { view } = open(selection);
    await tick(70_000);
    expect(view()).toMatchObject({ status: "paused", requestTraceId: id });
    expect(net.stream).toHaveBeenCalledOnce();
  });

  it("缺口暂停只保留最后一条流的握手编号", async () => {
    net.list.mockResolvedValue([{ ...machine, activeTasks: [task] }]);
    const traceId = "33333333-3333-4333-a333-333333333333";
    net.stream.mockImplementation(async function* (taskId, _after, _signal, onOpen) {
      onOpen?.(traceId);
      yield { taskId, seq: 3, type: "error", reason: "native_error" };
    });
    const { view } = open(selection);
    await tick(70_000);
    expect(view()).toMatchObject({ status: "paused", requestTraceId: traceId });
  });

  it("暂停显示最后一次失败的编号，重新连通后清除", async () => {
    net.list.mockResolvedValue([{ ...machine, activeTasks: [task] }]);
    const id = "22222222-2222-4222-9222-222222222222";
    net.stream.mockImplementation(async function* () {
      yield* [];
      throw new ApiError(503, "", id);
    });
    const { view } = open(selection);
    await tick(70_000);
    expect(view()).toMatchObject({ status: "paused", requestTraceId: id });
    net.stream.mockImplementation(async function* () {
      yield* [];
    });
    view().reconnect();
    await tick();
    expect(view().requestTraceId).toBeUndefined();
  });

  it("无进展时停在手动重连，重连只用 GET 且不重发生成", async () => {
    net.list.mockResolvedValue([{ ...machine, activeTasks: [task] }]);
    net.stream.mockImplementation(async function* () {
      yield* [];
    });
    const { view, refresh } = open(selection);
    await tick(70_000);
    expect(view().status).toBe("paused");
    const count = net.stream.mock.calls.length;
    await refresh();
    await tick(60_000);
    expect(net.stream.mock.calls.length).toBe(count);
    view().reconnect();
    await tick();
    expect(net.stream.mock.calls.length).toBe(count + 1);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("手动重连发现过期时仍只核实状态，不提交新的本机历史", async () => {
    net.page.mockResolvedValue(native);
    net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [task] }]);
    net.stream.mockImplementation(async function* () {
      yield* [];
    });
    const { view } = open(selection);
    await tick(70_000);
    expect(view().status).toBe("paused");
    net.get.mockRejectedValueOnce(rejected(10003));
    view().reconnect();
    await tick();
    expect(net.post).not.toHaveBeenCalled();
    expect(view().selection.taskId).toBeNull();
  });

  it.each([
    ["同一工具", target],
    ["另一台机器", { ...target, machineId: "m2" }],
    ["另一种工具", { ...target, harness: "pi" }],
    ["原操作行", other],
  ] as const)("重开时选中%s，改名失效后只按原机器和工具的完整清单恢复", async (_, start) => {
    const harness = machine.harnesses[0];
    net.list.mockResolvedValue([
      { ...machine, harnesses: [harness, { ...harness, harness: "pi", catalogId: "p1" }] },
      { ...machine, machineId: "m2", harnesses: [{ ...harness, catalogId: "m2-c1" }] },
    ]);
    net.page.mockImplementation(async ({ catalogId }) => ({ ...catalog, catalogId }));
    net.get.mockResolvedValueOnce({
      ...task,
      ...other,
      action: "rename",
      taskId: "op",
      state: "failed",
      reason: "target_changed",
    });
    const saved = { ...start, taskId: null, pendingTaskIds: ["op"] };
    const { view, refresh } = open(saved);
    const rename = { ...other, action: "rename" } as const;
    await tick();
    if (start.machineId !== other.machineId || start.harness !== other.harness) {
      expect(
        canSubmit(view(), { ...rename, machineId: start.machineId, harness: start.harness }),
      ).toBe(true);
      view().select({ ...target, taskId: null });
      await tick();
    }
    expect(view().catalog?.catalogId).toBe("c1");
    expect(canSubmit(view(), rename)).toBe(false);
    await refresh();
    expect(canSubmit(view(), rename)).toBe(false);
    net.list.mockResolvedValue([{ ...machine, harnesses: [{ ...harness, catalogId: "c2" }] }]);
    net.page.mockRejectedValueOnce(Error("offline"));
    await refresh();
    expect(view().catalogStatus).toBe("error");
    expect(canSubmit(view(), rename)).toBe(false);
    await refresh();
    expect(view().catalog?.catalogId).toBe("c2");
    expect(canSubmit(view(), rename)).toBe(true);
    expect(net.post).not.toHaveBeenCalled();
  });

  it.each(["rename", "archive"] as const)(
    "重开后首次摘要已定位另一行 %s，之后丢失回执不会占用当前会话",
    async (action) => {
      const saved = { ...target, taskId: null, pendingTaskIds: ["op"] };
      const running = { ...task, ...other, action, taskId: "op" };
      net.get.mockResolvedValueOnce(running).mockRejectedValueOnce(rejected(10003));
      const { view, refresh } = open(saved);
      await tick();
      expect(view().busy).toBe(false);
      expect(view().catalogStatus).toBe("ready");
      await refresh();
      expect(view().busy).toBe(false);
      expect(view().status).not.toBe("inspect");
      expect(snapshot()).toEqual({ ...saved, pendingMachines: { op: "m1" } });
      net.get.mockResolvedValueOnce({ ...running, state: "succeeded" });
      await refresh();
      expect(snapshot()).toEqual({ ...target, taskId: null });
      expect(net.get.mock.calls.map(([id]) => id)).toEqual(["op", "op", "op"]);
      expect(net.post).not.toHaveBeenCalled();
    },
  );

  it("其他行管理的回执丢失不能覆盖当前生成定位，核实后只清除待确认 ID", async () => {
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    const { view } = open(selection);
    await tick();
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValue(rejected(10003));
    await view()
      .submit({ ...other, taskId: "op", action: "rename", title: "新标题" })
      .catch(() => {});
    expect(snapshot()).toEqual({
      ...selection,
      pendingTaskIds: ["op"],
      pendingMachines: { op: "m1" },
    });
    view().reconnect();
    await tick();
    expect(view().status).not.toBe("inspect");
    expect(view().busy).toBe(false);
    view().acknowledge();
    expect(snapshot()).toEqual({
      ...selection,
      pendingTaskIds: ["op"],
      pendingMachines: { op: "m1" },
    });
    view().select(other);
    await tick();
    expect(view().status).toBe("inspect");
    view().acknowledge();
    expect(snapshot()).toEqual(other);
  });

  it("确认已受理时清掉仍保留的原稿，防止重连后误点再次发送", async () => {
    const { view } = open({ ...target, taskId: null });
    await tick();
    view().setDraft("问题");
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValueOnce(Error("offline"));
    await view()
      .submit(send)
      .catch(() => {});
    expect(view().draft).toBe("问题");
    view().reconnect();
    await tick();
    expect(view().draft).toBe("");
  });

  it.each(["问题", "下一条"])(
    "等发送回执时切换会话，查证受理后只清原目标原稿 %s",
    async (draft) => {
      const late = Promise.withResolvers<AgentTaskSummary>();
      net.post.mockReturnValueOnce(late.promise);
      const { view } = open({ ...target, taskId: null });
      await tick();
      view().setDraft("问题");
      const sent = expect(view().submit(send)).rejects.toMatchObject({ name: "AbortError" });
      view().setDraft(draft);
      view().select(other);
      view().setDraft("问题");
      await tick();
      expect(net.get.mock.calls.map(([id]) => id)).toEqual(["r1"]);
      expect(snapshot()).toEqual(other);
      expect(view().draft).toBe("问题");
      late.resolve(task);
      await sent;
      view().select({ ...target, taskId: null });
      await tick();
      expect(view().draft).toBe(draft === "问题" ? "" : draft);
      expect(net.post).toHaveBeenCalledTimes(1);
    },
  );

  it.each(["send", "create"] as const)("另一行未决 %s 只在原目标要求人工核实", async (action) => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    const original = { ...target, sessionId: action === "send" ? "s1" : null, taskId: null };
    const { view } = open(original);
    await tick();
    net.post.mockReturnValueOnce(late.promise);
    net.get.mockRejectedValue(rejected(10003));
    view().setDraft("问题");
    const input = action === "send" ? send : { ...directory, action, taskId: "r1", text: "问题" };
    const sent = expect(view().submit(input)).rejects.toMatchObject({ name: "AbortError" });
    view().select(other);
    late.resolve(task);
    await sent;
    await tick();
    expect(view().busy).toBe(false);
    expect(canSubmit(view(), { ...send, sessionId: "s2" })).toBe(true);
    view().acknowledge();
    expect(snapshot().pendingTaskIds).toEqual(["r1"]);
    view().select(original);
    await tick();
    expect(view().status).toBe("inspect");
    expect(view().draft).toBe("问题");
    await expect(view().submit(input)).rejects.toThrow();
    view().acknowledge();
    await tick();
    expect(snapshot().pendingTaskIds).toBeUndefined();
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("首次历史提交中切到另一行，原任务查无结果不能卡住新会话的读取和发送", async () => {
    net.page.mockResolvedValue(native);
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.post.mockReturnValueOnce(late.promise);
    net.get.mockRejectedValue(rejected(10003));
    net.stream.mockImplementation(async function* (taskId) {
      yield { taskId, type: "history", seq: 1, messages: [], before: null };
      yield { taskId, type: "done", seq: 2, sessionId: "s2" };
    });
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    const [first, signal] = net.post.mock.calls[0];
    view().select(other);
    expect(signal.aborted).toBe(true);
    late.resolve(summary(first));
    await tick();
    expect(net.get).toHaveBeenCalledWith(first.taskId, expect.any(AbortSignal));
    expect(view().selection).toEqual(other);
    expect(view().busy).toBe(false);
    expect(view().transcript?.target.sessionId).toBe("s2");
    expect(canSubmit(view(), { ...send, sessionId: "s2" })).toBe(true);
    await refresh();
    expect(view().status).toBe("idle");
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
    expect(snapshot()).toEqual(other);
  });

  it("首次历史回执丢失且查无任务，人工核对后保留错误，只在手动刷新时重读", async () => {
    net.page.mockResolvedValue(native);
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValueOnce(rejected(10003));
    net.stream.mockImplementation(async function* (taskId) {
      yield {
        taskId,
        type: "history",
        seq: 1,
        before: null,
        messages: [{ messageId: "saved", role: "user", text: "已保存", createdAt: time }],
      };
      yield { taskId, type: "done", seq: 2, sessionId: "s1" };
    });
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    expect(view().status).toBe("inspect");
    view().acknowledge();
    await tick();
    expect(view().status).toBe("error");
    expect(view().busy).toBe(false);
    await refresh();
    expect(view().status).toBe("error");
    expect(net.post).toHaveBeenCalledTimes(1);
    await view().refresh();
    await tick();
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
    expect(view().transcript?.history[0].text).toBe("已保存");
  });

  it.each(["history_changed", "target_changed"] as const)(
    "%s 切走后同版清单仍禁止改名归档，重新核对原生历史后才恢复",
    async (reason) => {
      net.page.mockResolvedValue({
        ...native,
        sessions: [native.sessions[0], catalog.sessions[1]],
      });
      net.stream.mockImplementationOnce(async function* (taskId) {
        yield { taskId, type: "error", seq: 1, reason };
      });
      const { view, refresh } = open({ ...target, taskId: null });
      await tick();
      expect(view().reason).toBe(reason);
      view().select(other);
      await tick();
      await refresh();
      const rename = { ...target, taskId: "rename", action: "rename", title: "新标题" } as const;
      expect(canSubmit(view(), rename)).toBe(false);
      await expect(
        view().submit({ ...target, taskId: "archive", action: "archive" }),
      ).rejects.toThrow();
      expect(canSubmit(view(), { ...rename, sessionId: "s2" })).toBe(true);
      net.stream.mockImplementationOnce(async function* (taskId) {
        yield { taskId, type: "history", seq: 1, messages: [], before: null };
        yield { taskId, type: "done", seq: 2, sessionId: "s1" };
      });
      view().select({ ...target, taskId: null });
      await tick();
      expect(canSubmit(view(), rename)).toBe(true);
      expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
    },
  );

  it("生成返回 target_changed 后切换会话不能绕过禁写，完整清单换版后恢复", async () => {
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    net.stream.mockImplementationOnce(async function* (taskId) {
      yield { taskId, seq: 1, type: "error", reason: "target_changed" };
    });
    await expect(view().submit(send)).rejects.toThrow("target_changed");
    view().select(other);
    await tick();
    const archive = { ...target, taskId: "op", action: "archive" } as const;
    expect(canSubmit(view(), archive)).toBe(false);
    net.list.mockResolvedValue([
      { ...machine, harnesses: [{ ...machine.harnesses[0], catalogId: "c2" }] },
    ]);
    net.page.mockResolvedValue({ ...catalog, catalogId: "c2" });
    await refresh();
    expect(canSubmit(view(), archive)).toBe(true);
  });

  it("切走后核实旧版本的发送已失效，不能把禁写加在刚更新的目录上", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.post.mockReturnValueOnce(late.promise);
    net.get.mockResolvedValueOnce({ ...task, state: "failed", reason: "target_changed" });
    const { view } = open({ ...target, taskId: null });
    await tick();
    const sent = expect(view().submit(send)).rejects.toMatchObject({ name: "AbortError" });
    net.list.mockResolvedValue([
      { ...machine, harnesses: [{ ...machine.harnesses[0], catalogId: "c2" }] },
    ]);
    net.page.mockResolvedValue({ ...catalog, catalogId: "c2" });
    view().select(other);
    late.resolve(task);
    await sent;
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["r1"]);
    expect(view().catalog?.catalogId).toBe("c2");
    expect(canSubmit(view(), { ...selection, action: "rename" })).toBe(true);
  });

  it("切走后从待核实的发送摘要得知目标失效，同版清单仍禁止改名", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.post.mockReturnValueOnce(late.promise);
    net.get.mockResolvedValueOnce({ ...task, state: "failed", reason: "target_changed" });
    const { view } = open({ ...target, taskId: null });
    await tick();
    const aborted = expect(view().submit(send)).rejects.toMatchObject({ name: "AbortError" });
    view().select(other);
    late.resolve(task);
    await aborted;
    await tick();
    expect(canSubmit(view(), { ...selection, action: "rename" })).toBe(false);
    expect(view().busy).toBe(false);
  });

  it("当前创建的机器摘要先于 bound 到达，草稿仍能编辑到正式绑定时", async () => {
    const { view, refresh } = open({ ...directory, sessionId: null, taskId: null });
    await tick();
    const gate = Promise.withResolvers<void>();
    net.stream.mockImplementationOnce(async function* (taskId) {
      await gate.promise;
      yield { taskId, seq: 1, type: "bound", sessionId: "s1" };
      yield { taskId, seq: 2, type: "done", sessionId: "s1" };
    });
    const created = view().submit({ ...directory, action: "create", taskId: "r1", text: "问题" });
    await tick();
    view().setDraft("初稿");
    const bound = { ...task, action: "create", lastSeq: 0 } as const;
    net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [bound] }]);
    net.get.mockResolvedValueOnce(bound);
    await refresh();
    view().setDraft("最新草稿");
    gate.resolve();
    await created;
    expect(view().selection).toEqual(selection);
    expect(view().draft).toBe("最新草稿");
  });

  it.each(["latest", "active"])(
    "create 受理后在 bound 前切走，%s 找回正式会话时只迁移这次任务的草稿",
    async (source) => {
      const directoryOnly = { ...directory, sessionId: null, taskId: null };
      const { view } = open(directoryOnly);
      await tick();
      const gate = Promise.withResolvers<void>();
      net.stream.mockImplementationOnce(async function* (taskId) {
        await gate.promise;
        yield { taskId, seq: 1, type: "bound", sessionId: "s1" };
      });
      view().setDraft("问题");
      const request = view().submit({ ...directory, action: "create", taskId: "r1", text: "问题" });
      const aborted = expect(request).rejects.toMatchObject({ name: "AbortError" });
      await tick();
      expect(view().draft).toBe("");
      expect(view().selection.taskId).toBe("r1");
      view().setDraft("新会话下一条");
      view().select(other);
      view().setDraft("另一行");
      gate.resolve();
      await aborted;
      await tick();
      const bound = { ...task, action: "create" } as const;
      if (source === "latest") net.latest.mockResolvedValueOnce({ ...bound, state: "succeeded" });
      else net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [bound] }]);
      view().select({ ...target, taskId: source === "latest" ? null : "r1" });
      await tick();
      expect(view().selection).toEqual(selection);
      expect(view().draft).toBe("新会话下一条");
      view().select(other);
      expect(view().draft).toBe("另一行");
      view().select(directoryOnly);
      expect(view().draft).toBe("");
      expect(net.post).toHaveBeenCalledTimes(1);
      expect(JSON.stringify([...net.storage])).not.toMatch(/下一条|另一行|问题/);
    },
  );

  it.each(["latest", "active"])(
    "创建中切走后从 %s 找回绑定，模型和强度只随任务迁移，不覆盖目录新稿",
    async (source) => {
      const fresh = { ...directory, sessionId: null, taskId: null };
      const choice = { modelKey: "b", effort: "high" };
      const gate = Promise.withResolvers<void>();
      net.page.mockResolvedValue(withModels);
      net.stream.mockImplementationOnce(async function* (taskId) {
        await gate.promise;
        yield { taskId, seq: 1, type: "bound", sessionId: "s1" };
      });
      const { view } = open(fresh);
      await tick();
      view().setModelChoice(choice);
      view().setDraft("问题");
      const sent = expect(
        view().submit(buildTask(fresh, { action: "create", text: "问题" }, "r1", choice)),
      ).rejects.toMatchObject({ name: "AbortError" });
      await tick();
      view().setDraft("活动行草稿");
      view().select(fresh);
      gate.resolve();
      await sent;
      await tick();
      view().setModelChoice({ modelKey: "c" });
      view().setDraft("新建草稿");
      const bound = { ...task, action: "create" } as const;
      if (source === "latest") net.latest.mockResolvedValueOnce({ ...bound, state: "succeeded" });
      else net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [bound] }]);
      view().select({ ...target, taskId: source === "latest" ? null : "r1" });
      await tick();
      expect(view()).toMatchObject({ selection, draft: "活动行草稿", modelChoice: choice });
      view().select(fresh);
      await tick();
      expect(view()).toMatchObject({ draft: "新建草稿", modelChoice: { modelKey: "c" } });
      expect(net.post).toHaveBeenCalledTimes(1);
      expect(JSON.stringify([...net.storage])).not.toMatch(/草稿|问题|modelKey|effort/);
    },
  );

  it.each([undefined, "下一条", "问题"])(
    "创建回执前切走再选已绑定行，只清已发原稿，保留正式会话的新输入 %s",
    async (next) => {
      const post = Promise.withResolvers<AgentTaskSummary>();
      const lookup = Promise.withResolvers<AgentTaskSummary>();
      const bound = { ...task, action: "create" } as const;
      const { view } = open({ ...directory, sessionId: null, taskId: null });
      await tick();
      net.post.mockReturnValueOnce(post.promise);
      net.get.mockReturnValueOnce(lookup.promise).mockReturnValueOnce(lookup.promise);
      net.list.mockResolvedValue([{ ...machine, activeTasks: [bound] }]);
      view().setDraft("问题");
      const created = view().submit({ ...directory, taskId: "r1", action: "create", text: "问题" });
      const aborted = expect(created).rejects.toMatchObject({ name: "AbortError" });
      view().select(other);
      await tick();
      view().select(selection);
      if (next !== undefined) view().setDraft(next);
      lookup.resolve(bound);
      post.resolve(bound);
      await aborted;
      await tick();
      expect(view().draft).toBe(next ?? "");
      expect(view().selection).toEqual(selection);
      expect(snapshot()).toEqual(selection);
      expect(net.post).toHaveBeenCalledTimes(1);
    },
  );

  it("历史查证超时后切到其他目标重开，只读任务不会变成全局未决写入", async () => {
    net.page.mockResolvedValue({ ...native, sessions: [native.sessions[0], catalog.sessions[1]] });
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValue(Error("timeout"));
    const first = open({ ...target, taskId: null });
    await tick();
    expect(first.view().status).toBe("verifying");
    first.view().select(other);
    await tick();
    first.stop();
    const reopened = open();
    await tick();
    expect(reopened.view().selection).toEqual(other);
    expect(reopened.view().busy).toBe(false);
    expect(canSubmit(reopened.view(), { ...send, sessionId: "s2" })).toBe(true);
    expect(net.get).toHaveBeenCalledTimes(2);
    expect(snapshot()).toEqual(other);
  });

  it("首次历史查回的流终态报错后保留失败，只允许手动刷新重读", async () => {
    net.page.mockResolvedValue(native);
    net.post.mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValueOnce(Error("timeout")).mockImplementation(async (taskId) => ({
      ...task,
      action: "history",
      taskId,
      state: "failed",
      lastSeq: 1,
      reason: "native_error",
    }));
    net.stream
      .mockImplementationOnce(async function* (taskId) {
        yield { taskId, type: "error", seq: 1, reason: "native_error" };
      })
      .mockImplementationOnce(async function* (taskId) {
        yield { taskId, type: "history", seq: 1, before: null, messages: [] };
        yield { taskId, type: "done", seq: 2, sessionId: "s1" };
      });
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    view().reconnect();
    await tick();
    expect(view().status).toBe("error");
    expect(view().busy).toBe(false);
    await refresh();
    expect(view().status).toBe("error");
    expect(net.post).toHaveBeenCalledTimes(1);
    await view().refresh();
    await tick();
    expect(view().transcript?.terminal).toBe(true);
    expect(view().reason).toBeNull();
    expect(view().status).toBe("idle");
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
  });

  it("首次无游标历史限流后只允许手动重读，自动刷新保留错误", async () => {
    net.page.mockResolvedValue(native);
    net.post.mockRejectedValueOnce(rejected(10005));
    net.stream.mockImplementation(async function* (taskId) {
      yield {
        taskId,
        type: "history",
        seq: 1,
        before: null,
        messages: [{ messageId: "h1", role: "user", text: "已保存", createdAt: time }],
      };
      yield { taskId, type: "done", seq: 2, sessionId: "s1" };
    });
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    expect(view().status).toBe("error");
    await refresh();
    expect(net.post).toHaveBeenCalledTimes(1);
    expect(view().status).toBe("error");
    await view().refresh();
    await tick();
    expect(view().transcript?.history[0].text).toBe("已保存");
    await refresh();
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
  });

  it("首次 history 的回执及查证都丢失，重连用原任务恢复，无需重新下发", async () => {
    net.page.mockResolvedValue(native);
    net.post.mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValueOnce(Error("timeout")).mockImplementation(async (taskId) => ({
      ...task,
      taskId,
      action: "history",
      state: "succeeded",
      lastSeq: 2,
    }));
    net.stream.mockImplementation(async function* (taskId) {
      yield {
        taskId,
        type: "history",
        seq: 1,
        before: null,
        messages: [{ messageId: "h1", text: "已落盘", role: "user", createdAt: time }],
      };
      yield { taskId, type: "done", seq: 2, sessionId: "s1" };
    });
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    expect(view().status).toBe("verifying");
    const id = net.post.mock.calls[0][0].taskId;
    view().reconnect();
    await tick();
    expect(net.stream.mock.calls.map(([taskId, after]) => [taskId, after])).toEqual([[id, 0]]);
    expect(view().transcript?.history[0].text).toBe("已落盘");
    expect(view().selection.taskId).toBeNull();
    await refresh();
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("重连翻页沿用原先的 before，保留当前窗口，不在本地持久化游标", async () => {
    net.page.mockResolvedValue(native);
    net.stream.mockImplementation(async function* (taskId) {
      const older = taskId === "page2";
      yield {
        taskId,
        type: "history",
        seq: 1,
        before: older ? null : "cursor",
        messages: [{ messageId: older ? "h1" : "h2", text: "提问", role: "user", createdAt: time }],
      };
      yield { taskId, type: "done", seq: 2, sessionId: "s1" };
    });
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.post.mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValueOnce(Error("timeout")).mockResolvedValue({
      ...task,
      taskId: "page2",
      action: "history",
      state: "succeeded",
      lastSeq: 2,
    });
    await view()
      .submit({ ...target, taskId: "page2", action: "history", before: "cursor" })
      .catch(() => {});
    expect(snapshot()).toEqual({ ...target, taskId: null });
    expect([...net.storage.keys()]).toEqual([key]);
    net.list.mockResolvedValueOnce([offline]);
    await view().refresh();
    expect(view().status).toBe("offline");
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["page2"]);
    view().reconnect();
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["page2", "page2"]);
    expect(view().transcript?.history.map((m) => m.messageId)).toEqual(["h1", "h2"]);
    expect(net.post).toHaveBeenCalledTimes(2);
  });

  it("旧版翻页记录迁移后保留设备归属，离线不核实，上线不拼接旧页", async () => {
    const saved = {
      ...target,
      taskId: null,
      pendingTaskIds: ["page2"],
      pendingMachines: { page2: "m1" },
    };
    net.list.mockResolvedValueOnce([offline]);
    net.get.mockResolvedValueOnce({
      ...task,
      taskId: "page2",
      action: "history",
      state: "succeeded",
      lastSeq: 2,
    });
    const { refresh } = open(saved);
    await tick();
    expect(snapshot()).toEqual(saved);
    expect(net.get).not.toHaveBeenCalled();
    await refresh();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["page2"]);
    expect(net.page.mock.invocationCallOrder[0]).toBeLessThan(net.get.mock.invocationCallOrder[0]);
    expect(net.stream).not.toHaveBeenCalled();
    expect(net.post).not.toHaveBeenCalled();
    expect(snapshot()).toEqual({ ...target, taskId: null });
  });

  it("关页前的翻页只剩任务 ID 时先核实，再从无游标的最新历史重建", async () => {
    localStorage.setItem(
      key,
      JSON.stringify({ ...target, taskId: null, pendingTaskIds: ["page2"] }),
    );
    net.page.mockResolvedValue(native);
    net.get.mockResolvedValue({
      ...task,
      taskId: "page2",
      action: "history",
      state: "succeeded",
      lastSeq: 2,
    });
    net.stream.mockImplementation(async function* (taskId) {
      const older = taskId === "page2";
      yield {
        taskId,
        type: "history",
        seq: 1,
        before: older ? null : "cursor",
        messages: [
          { messageId: older ? "old" : "latest", text: "提问", role: "user", createdAt: time },
        ],
      };
      yield { taskId, type: "done", seq: 2, sessionId: "s1" };
    });
    const { view, refresh } = open();
    await tick();
    expect(net.get).toHaveBeenCalledWith("page2", expect.any(AbortSignal));
    expect(view().transcript?.history.map((m) => m.messageId)).toEqual(["latest"]);
    expect(view().transcript?.before).toBe("cursor");
    expect(net.get.mock.invocationCallOrder[0]).toBeLessThan(
      net.latest.mock.invocationCallOrder[0],
    );
    await refresh();
    await tick();
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual(["history"]);
    expect(net.post.mock.calls[0][0]).not.toHaveProperty("before");
    expect(net.stream.mock.calls.map(([id]) => id)).not.toContain("page2");
    expect(snapshot()).toEqual({ ...target, taskId: null });
  });

  it("没有原窗口时，离线重开和多次刷新只查机器，上线才核实旧任务并回放最新生成", async () => {
    localStorage.setItem(key, JSON.stringify({ ...selection, pendingTaskIds: ["page2"] }));
    net.list.mockResolvedValue([{ ...machine, online: false }]);
    net.get.mockResolvedValue({
      ...task,
      taskId: "page2",
      action: "history",
      state: "succeeded",
      lastSeq: 2,
    });
    net.latest.mockResolvedValue({ ...task, taskId: "r2", state: "succeeded", lastSeq: 5 });
    const { view, refresh } = open();
    await tick();
    await refresh();
    expect(view().status).toBe("offline");
    expect(view().transcript).toBeNull();
    for (const request of [net.get, net.page, net.latest, net.post, net.stream])
      expect(request).not.toHaveBeenCalled();
    expect(snapshot().pendingTaskIds).toEqual(["page2"]);
    net.list.mockResolvedValue([machine]);
    await refresh();
    await tick();
    expect(net.stream.mock.calls.map(([id]) => id)).toEqual(["r2"]);
    expect(view().selection.taskId).toBe("r2");
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(net.post).not.toHaveBeenCalled();
  });

  it("重新核对归档已成功时，清除当前选择、旧正文和草稿", async () => {
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    const { view } = open(selection);
    await tick();
    view().setDraft("未提交");
    net.post.mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValueOnce(Error("timeout")).mockResolvedValue({
      ...task,
      action: "archive",
      taskId: "op",
      state: "succeeded",
      lastSeq: 1,
    });
    await view()
      .submit({ ...target, taskId: "op", action: "archive" })
      .catch(() => {});
    view().reconnect();
    await tick();
    expect(view().selection.sessionId).toBeNull();
    expect(view().transcript).toBeNull();
    expect(view().draft).toBe("");
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("create 等回执时另一行改名不能覆盖任务定位，重开可从已完成的 create 恢复", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    net.post.mockReturnValueOnce(late.promise).mockImplementationOnce(async (input) => ({
      ...summary(input),
      state: "succeeded",
      lastSeq: 1,
    }));
    const { view, stop } = open({ ...directory, taskId: null, sessionId: null });
    await tick();
    const posting = view()
      .submit({ ...directory, action: "create", taskId: "r1", text: "问题" })
      .catch(() => {});
    await view().submit({ ...other, taskId: "op", action: "rename", title: "新标题" });
    const saved = snapshot();
    stop();
    late.resolve({ ...task, action: "create" });
    await posting;
    net.get.mockResolvedValue({ ...task, action: "create", state: "succeeded", lastSeq: 3 });
    net.stream.mockImplementation(async function* (taskId) {
      yield { taskId, type: "user", seq: 1, messageId: "u1", text: "问题", createdAt: time };
      yield { taskId, type: "bound", seq: 2, sessionId: "s1" };
      yield { taskId, type: "done", seq: 3, sessionId: "s1" };
    });
    const reopened = open();
    await tick();
    expect(saved).toEqual({
      ...directory,
      sessionId: null,
      taskId: "r1",
      pendingTaskIds: ["r1"],
      pendingMachines: { r1: "m1" },
    });
    expect(reopened.view().selection).toEqual(selection);
    expect(reopened.view().transcript?.user?.text).toBe("问题");
    expect(net.post).toHaveBeenCalledTimes(2);
  });

  it("人工确认只移除当前查无结果的 ID，不能误删更早发出的另一行请求", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.post.mockReturnValueOnce(late.promise).mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValueOnce(rejected(10003));
    const rename = view().submit({ ...other, taskId: "op", action: "rename", title: "新标题" });
    await view()
      .submit(send)
      .catch(() => {});
    expect(view().status).toBe("inspect");
    view().acknowledge();
    const saved = snapshot();
    late.resolve({
      ...task,
      taskId: "op",
      sessionId: "s2",
      action: "rename",
      state: "succeeded",
      lastSeq: 1,
    });
    await rename;
    expect(saved).toEqual({
      ...target,
      taskId: null,
      pendingTaskIds: ["op"],
      pendingMachines: { op: "m1" },
    });
    expect(snapshot().pendingTaskIds).toBeUndefined();
  });

  it("前台核对到未读事件才替换挂起的读流，按原游标继续且同时只有一个读者", async () => {
    net.list.mockResolvedValueOnce([{ ...machine, activeTasks: [task] }]);
    let readers = 0;
    let peak = 0;
    net.stream.mockImplementation(async function* (id, after, signal) {
      peak = Math.max(peak, ++readers);
      try {
        if (after === 0) {
          yield* events.slice(0, 3);
          await new Promise<void>((resolve) =>
            signal.addEventListener("abort", () => resolve(), { once: true }),
          );
        } else yield* events.slice(after);
      } finally {
        readers--;
      }
    });
    const { view, refresh } = open(selection);
    await tick();
    await refresh();
    await refresh();
    expect(net.stream).toHaveBeenCalledTimes(1);
    net.get.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    // 前台刚核对在线和摘要。即使下次清单请求失败，也不应阻塞本次按新摘要续流。
    net.list.mockResolvedValueOnce([machine]).mockRejectedValue(Error("timeout"));
    await refresh();
    await tick();
    expect(net.stream.mock.calls.map(([id, after]) => [id, after])).toEqual([
      ["r1", 0],
      ["r1", 3],
    ]);
    expect(peak).toBe(1);
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(view().transcript?.terminal).toBe(true);
    expect(net.post).not.toHaveBeenCalled();
  });

  it("其他行后到的查无结果响应不能改变当前人工确认的任务", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.post.mockReturnValueOnce(late.promise).mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValue(rejected(10003));
    const rename = view()
      .submit({ ...other, taskId: "op", action: "rename", title: "新标题" })
      .catch(() => {});
    await view()
      .submit(send)
      .catch(() => {});
    expect(view().status).toBe("inspect");
    late.reject(Error("offline"));
    await rename;
    await view().refresh();
    expect(view().status).toBe("inspect");
    view().acknowledge();
    expect(snapshot()).toEqual({
      ...target,
      taskId: null,
      pendingTaskIds: ["op"],
      pendingMachines: { op: "m1" },
    });
  });

  it("另一行仍在等待回执不妨碍查证当前发送，也不提前查证在途请求", async () => {
    const late = Promise.withResolvers<AgentTaskSummary>();
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.post.mockReturnValueOnce(late.promise).mockRejectedValueOnce(Error("timeout"));
    net.get.mockRejectedValueOnce(Error("timeout"));
    const rename = view().submit({ ...other, taskId: "op", action: "rename", title: "新标题" });
    await view()
      .submit(send)
      .catch(() => {});
    view().reconnect();
    await tick();
    const saved = snapshot();
    late.resolve({
      ...task,
      action: "rename",
      taskId: "op",
      sessionId: "s2",
      state: "succeeded",
      lastSeq: 1,
    });
    await rename;
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["r1", "r1"]);
    expect(saved).toEqual({ ...selection, pendingTaskIds: ["op"], pendingMachines: { op: "m1" } });
    expect(view().transcript?.assistants[0].text).toBe("回答");
  });

  it("上次确认按钮的延迟回调不能移除下一条待确认记录", async () => {
    localStorage.setItem(key, JSON.stringify({ ...selection, pendingTaskIds: ["r1", "op"] }));
    net.get.mockRejectedValue(rejected(10003));
    const { view } = open();
    await tick();
    const first = view().acknowledge;
    first();
    await tick();
    expect(view().status).toBe("inspect");
    first();
    expect(snapshot().pendingTaskIds).toEqual(["op"]);
    view().acknowledge();
    expect(snapshot().pendingTaskIds).toBeUndefined();
  });

  it("清单换版从第零页重读，旧页和失败的刷新不能覆盖完整目录", async () => {
    const version = (catalogId: string) => ({
      ...machine,
      harnesses: [{ ...machine.harnesses[0], catalogId, parts: 2 }],
    });
    net.list
      .mockResolvedValueOnce([version("c1")])
      .mockResolvedValueOnce([version("c2")])
      .mockResolvedValue([version("c3")]);
    net.page
      .mockResolvedValueOnce({ ...catalog, parts: 2 })
      .mockRejectedValueOnce(rejected(10009))
      .mockResolvedValueOnce({ ...catalog, catalogId: "c2", parts: 2, sessions: [] })
      .mockResolvedValueOnce({ ...catalog, catalogId: "c2", parts: 2, part: 1, workspaces: [] })
      .mockRejectedValue(new Error("offline"));
    const { view, refresh } = open({ ...directory, sessionId: null, taskId: null });
    await tick();
    expect(net.page.mock.calls.map(([q]) => [q.catalogId, q.part])).toEqual([
      ["c1", 0],
      ["c1", 1],
      ["c2", 0],
      ["c2", 1],
    ]);
    expect(view().catalog?.sessions).toHaveLength(2);
    await refresh();
    expect(view().catalog?.catalogId).toBe("c2");
    expect(view().catalogStatus).toBe("error");
  });

  it.each(["收起", "离线收起", "重连后收起", "切换", "退出"])(
    "展开中的实时工具与思考延后历史替换：%s",
    async (end) => {
      const finish = Promise.withResolvers<void>();
      let localText: string | undefined;
      const tool = {
        type: "tool",
        id: "p",
        callId: "call",
        name: "read",
        phase: "finished",
        output: "旧结果",
      } as const;
      net.page.mockResolvedValue(native);
      net.stream.mockImplementation(async function* (taskId) {
        if (taskId === "r1") {
          yield* events.slice(0, 2);
          const part = { type: "part", taskId, messageId: "a1", op: "put" } as const;
          yield { ...part, seq: 3, part: tool };
          yield { ...part, seq: 4, part: { type: "reasoning", id: "r", text: "思考" } };
          await finish.promise;
          yield { ...part, seq: 5, part: { ...tool, redacted: true, output: undefined } };
          yield { type: "done", taskId, seq: 6, sessionId: "s1" };
          return;
        }
        yield {
          taskId,
          seq: 1,
          type: "history",
          before: "cursor",
          messages: [
            { messageId: "native", role: "assistant", createdAt: time, text: localText ?? taskId },
          ],
        };
        yield { taskId, seq: 2, type: "done", sessionId: "s1" };
      });
      const { view, refresh } = open({ ...target, taskId: null });
      await tick();
      const sent = view().submit(send);
      await tick();
      const liveId = view().transcript!.ids.next;
      const closeTool = view().holdLiveMessage?.(liveId);
      const closeReasoning = view().holdLiveMessage?.(liveId);
      finish.resolve();
      await sent;
      expect(view().transcript?.taskId).toBe("r1");
      expect(view().transcript?.terminal).toBe(true);
      expect(view().transcript?.assistants[0].parts?.[0]).toMatchObject({ redacted: true });
      expect(JSON.stringify(view().transcript)).not.toContain("旧结果");
      expect(view().busy).toBe(false);
      expect(net.post.mock.calls.map(([input]) => input.action)).toEqual([
        "history",
        "send",
        "history",
      ]);
      const historyTask = net.post.mock.calls[2][0].taskId;
      net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 6 });
      await refresh();
      closeTool?.();
      expect(view().transcript?.taskId).toBe("r1");
      expect(net.post).toHaveBeenCalledTimes(3);
      expect(snapshot()).toEqual(selection);
      if (end === "切换") view().select(other);
      if (end === "退出") clearAgentSelection(7);
      if (end === "离线收起" || end === "重连后收起") {
        const frozen = view().transcript;
        const contentCalls = () =>
          [net.page, net.latest, net.get, net.stream, net.post].map((api) => api.mock.calls.length);
        const before = contentCalls();
        net.list.mockResolvedValue([offline]);
        await refresh();
        if (end === "离线收起") closeReasoning?.();
        localText = "离线时本机新增";
        await refresh();
        await tick();
        expect(view().status).toBe("offline");
        expect(view().transcript).toBe(frozen);
        expect(contentCalls()).toEqual(before);
        const lastOfflinePoll = net.list.mock.invocationCallOrder.at(-1)!;

        net.list.mockResolvedValue([machine]);
        await refresh();
        await tick();
        expect(view().catalog?.catalogId).toBe("c1");
        expect(net.post.mock.calls.map(([input]) => input.action)).toEqual([
          "history",
          "send",
          "history",
          "history",
        ]);
        expect(net.page.mock.invocationCallOrder.at(-1)).toBeGreaterThan(lastOfflinePoll);
        expect(net.page.mock.invocationCallOrder.at(-1)).toBeLessThan(
          net.latest.mock.invocationCallOrder.at(-1)!,
        );
        expect(net.latest.mock.invocationCallOrder.at(-1)).toBeLessThan(
          net.post.mock.invocationCallOrder.at(-1)!,
        );
        if (end === "重连后收起") {
          expect(view().transcript).toBe(frozen);
          closeReasoning?.();
        }
        const fresh = net.post.mock.calls[3][0].taskId;
        expect(fresh).not.toBe(historyTask);
        expect(view().transcript?.taskId).toBe(fresh);
        expect(view().transcript?.history[0].text).toBe(localText);
        expect(view().transcript?.before).toBe("cursor");
        net.list.mockResolvedValue([
          { ...machine, harnesses: [{ ...machine.harnesses[0], catalogId: "c2" }] },
        ]);
        net.page.mockResolvedValue({ ...native, catalogId: "c2" });
        await refresh();
        await refresh();
        await tick();
        expect(view().catalog?.catalogId).toBe("c2");
        expect(view().transcript?.taskId).toBe(fresh);
        expect(view().transcript?.history[0].text).toBe(localText);
        expect(snapshot()).toEqual(selection);
        expect(net.post).toHaveBeenCalledTimes(4);
        expect(net.stream).toHaveBeenCalledTimes(4);
        expect(net.stream.mock.calls.filter(([id]) => id === "r1")).toHaveLength(1);
        return;
      }
      closeReasoning?.();
      await tick();
      if (end === "收起") {
        expect(net.post).toHaveBeenCalledTimes(3);
        expect(view().transcript?.taskId).toBe(historyTask);
        expect(view().transcript?.history[0].text).toBe(historyTask);
        expect(view().transcript?.before).toBe("cursor");
      } else if (end === "切换") {
        expect(view().selection.sessionId).toBe(other.sessionId);
        expect(view().transcript?.taskId).not.toBe(historyTask);
      } else expect(view().transcript).toBeNull();
    },
  );

  it.each(["发送", "恢复订阅", "查询时收起", "切换会话"])(
    "详情展开时接续历史：%s",
    async (mode) => {
      const finishA = Promise.withResolvers<void>();
      const startB = Promise.withResolvers<void>();
      const sessionId = mode === "切换会话" ? "s2" : "s1";
      const saved = [
        { messageId: "native-u", role: "user", text: "A?", createdAt: time },
        { messageId: "native-a", role: "assistant", text: "A!", createdAt: time },
      ] as const;
      net.page.mockResolvedValue(native);
      net.latest.mockResolvedValueOnce({ ...task, state: "succeeded", lastSeq: 4 });
      const prior = sessionId === "s2" ? [] : [...saved];
      const question = {
        messageId: "native-b",
        role: "user",
        text: "B?",
        createdAt: time,
      } as const;
      let finished = false;
      net.stream.mockImplementation(async function* (taskId) {
        if (taskId === "r1") {
          yield events[0];
          yield { type: "user", taskId, seq: 2, messageId: "u", text: "A?", createdAt: time };
          yield {
            type: "part",
            taskId,
            seq: 3,
            messageId: "a",
            op: "put",
            part: { type: "reasoning", id: "part", text: "展开中" },
          };
          await finishA.promise;
          yield { type: "done", taskId, seq: 4, sessionId: "s1" };
        } else if (taskId === "r2") {
          await startB.promise;
          yield { type: "history", taskId, seq: 1, before: "older", messages: prior };
          yield { type: "user", taskId, seq: 2, messageId: "u", text: "B?", createdAt: time };
          finished = true;
          yield { type: "done", taskId, seq: 3, sessionId };
        } else {
          const messages = finished ? [...prior, question] : [...saved];
          yield { type: "history", taskId, seq: 1, before: "older", messages };
          yield { type: "done", taskId, seq: 2, sessionId: finished ? sessionId : "s1" };
        }
      });
      const { view, refresh } = open(selection);
      await tick();
      const close = view().holdLiveMessage(view().transcript!.ids.next)!;
      finishA.resolve();
      await tick();
      expect(view().transcript?.taskId).toBe("r1");
      expect(view().busy).toBe(false);
      net.latest.mockImplementationOnce(async () => {
        if (mode === "查询时收起") close();
        return { ...task, sessionId, taskId: "r2", state: "queued", lastSeq: 0 };
      });
      let sent: Promise<void> | undefined;
      if (mode === "发送") sent = view().submit({ ...send, taskId: "r2", text: "B?" });
      else if (mode === "切换会话") view().select(other);
      else await refresh();
      await tick();
      expect(view().status).toBe("queued");
      const queued = view().transcript!;
      expect(queued.taskId).toBe("r2");
      expect(toMessages(queued).map((m) => m.message.content)).toEqual(
        sessionId === "s2" ? [] : mode === "发送" ? ["A?", "A!", "B?"] : ["A?", "A!"],
      );
      expect(queued.before).toBe(sessionId === "s2" ? null : "older");
      if (mode !== "查询时收起") close();
      expect(view().transcript).toBe(queued);
      startB.resolve();
      await sent;
      await tick();
      expect(view().busy).toBe(false);
      expect(toMessages(view().transcript!).map((m) => m.message.content)).toEqual(
        sessionId === "s2" ? ["B?"] : ["A?", "A!", "B?"],
      );
    },
  );

  it("在线完成后整页换成原生历史，摘要刷新不重复 POST，生成定位不被历史 ID 替换", async () => {
    net.page.mockResolvedValue(native);
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    net.stream
      .mockImplementationOnce(async function* () {
        yield* events;
      })
      .mockImplementation(async function* (taskId) {
        yield {
          taskId,
          seq: 1,
          type: "history",
          messages: [{ messageId: "h1", role: "user", text: "已落盘", createdAt: time }],
          before: "cursor",
        };
        yield { taskId, seq: 2, type: "done", sessionId: "s1" };
      });
    const { view, refresh } = open(selection);
    await tick();
    expect(view().transcript?.history[0].text).toBe("已落盘");
    expect(view().transcript?.user).toBeNull();
    await refresh();
    await tick();
    expect(net.post).toHaveBeenCalledTimes(1);
    expect(snapshot()).toEqual(selection);
    const previous = view().transcript;
    net.stream.mockImplementationOnce(async function* (taskId) {
      yield { taskId, seq: 1, type: "history", messages: [], before: null };
      yield { taskId, seq: 2, type: "error", reason: "history_changed" };
    });
    await view()
      .submit({ ...target, action: "history", taskId: "h2", before: "cursor" })
      .catch(() => {});
    expect(view().transcript).toBe(previous);
    expect(view().reason).toBe("history_changed");
  });

  it("本页发出生成后再读一次本机历史，失败不丢回复，不掩盖生成失败原因", async () => {
    net.page.mockResolvedValue(native);
    net.stream.mockImplementation(async function* (taskId) {
      if (taskId === "r1") {
        yield* events.slice(0, 3);
        yield { taskId, seq: 4, type: "error", reason: "approval_required" };
      } else {
        yield { taskId, seq: 1, type: "history", messages: [], before: null };
        yield { taskId, seq: 2, type: "done", sessionId: "s1" };
      }
    });
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.stream.mockImplementationOnce(async function* (taskId) {
      yield* events.slice(0, 3);
      yield { taskId, seq: 4, type: "error", reason: "approval_required" };
    });
    net.post
      .mockImplementationOnce(async (input) => summary(input))
      .mockRejectedValueOnce(rejected(10005));
    await view()
      .submit(send)
      .catch(() => {});
    await tick();
    expect(net.post.mock.calls.map(([input]) => input.action)).toEqual([
      "history",
      "send",
      "history",
    ]);
    expect(view().transcript?.assistants[0].text).toBe("回");
    expect(view().reason).toBe("approval_required");
    expect(view().busy).toBe(false);
  });

  it("正在加载清单时旧摘要延迟失败不能覆盖新选择", async () => {
    const late = Promise.withResolvers<AgentMachine[]>();
    const { view, refresh } = open({ ...target, taskId: null });
    await tick();
    net.list.mockReturnValueOnce(late.promise);
    const first = refresh();
    await refresh();
    const current = view();
    late.reject(Error("offline"));
    await first;
    expect(view()).toBe(current);
  });

  it("管理成功后刷新摘要失败时仍保留成功结果并停止用旧清单写入", async () => {
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.list.mockRejectedValueOnce(Error("offline"));
    net.stream.mockImplementationOnce(async function* (taskId) {
      yield { taskId, seq: 1, type: "done", sessionId: "s1", title: "新标题" };
    });
    await expect(
      view().submit({ ...target, taskId: "op", action: "rename", title: "新标题" }),
    ).resolves.toBeUndefined();
    expect(view().catalog?.sessions[0].title).toBe("新标题");
    expect(view().catalogStatus).toBe("error");
    await expect(view().submit(send)).rejects.toThrow();
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("被短操作占用，确认已经释放时重新定位并读取最新生成", async () => {
    net.list.mockResolvedValueOnce([
      { ...machine, activeTasks: [{ ...task, action: "rename", taskId: "op" }] },
    ]);
    net.get.mockResolvedValueOnce({
      ...task,
      action: "rename",
      taskId: "op",
      state: "succeeded",
      lastSeq: 1,
    });
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    const { view } = open({ ...target, taskId: null });
    await tick();
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(net.post).not.toHaveBeenCalled();
  });

  it("回执与查证均中断，重新核实时只用 GET 追踪已经受理的生成", async () => {
    const { view } = open({ ...target, taskId: null });
    await tick();
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValueOnce(Error("offline"));
    await view()
      .submit(send)
      .catch(() => {});
    expect(view().status).toBe("verifying");
    expect(snapshot()).toEqual({
      ...selection,
      pendingTaskIds: ["r1"],
      pendingMachines: { r1: "m1" },
    });
    view().reconnect();
    await tick();
    expect(view().transcript?.assistants[0].text).toBe("回答");
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("回执丢失且单次查无任务，核对后用户可回到目录手动开始", async () => {
    const { view } = open({ ...directory, sessionId: null, taskId: null });
    await tick();
    net.post.mockRejectedValueOnce(Error("offline"));
    net.get.mockRejectedValue(rejected(10003));
    await view()
      .submit({ ...directory, action: "create", taskId: "r1", text: "问题" })
      .catch(() => {});
    expect(view().status).toBe("inspect");
    expect(view().busy).toBe(true);
    view().acknowledge();
    await tick();
    expect(view().selection.taskId).toBeNull();
    expect(view().busy).toBe(false);
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("前插过期页面或生成未同步时，不派发历史操作", async () => {
    net.page.mockResolvedValue(native);
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    net.stream
      .mockImplementationOnce(async function* () {
        yield* events;
      })
      .mockImplementationOnce(async function* (taskId) {
        yield { taskId, seq: 1, type: "error", reason: "history_changed" };
      });
    const { view } = open(selection);
    await tick();
    const previous = view().transcript;
    await expect(
      view().submit({ ...target, action: "history", taskId: "h1", before: "wrong" }),
    ).rejects.toThrow();
    expect(net.post).toHaveBeenCalledTimes(1);
    expect(view().transcript).toBe(previous);
  });

  it("非当前行管理走摘要，当前草稿和回复保持不变", async () => {
    net.latest.mockResolvedValue({ ...task, state: "succeeded", lastSeq: 5 });
    const { view } = open(selection);
    await tick();
    const transcript = view().transcript;
    view().setDraft("待发送");
    net.get.mockResolvedValue({
      ...task,
      taskId: "op",
      action: "rename",
      sessionId: "s2",
      state: "succeeded",
      lastSeq: 1,
    });
    const pending = view().submit({ ...other, taskId: "op", action: "rename", title: "新标题" });
    await tick(3000);
    await pending;
    expect(view().draft).toBe("待发送");
    expect(view().transcript).toBe(transcript);
    expect(view().selection).toEqual(selection);
    expect(net.get).toHaveBeenCalledWith("op", expect.any(AbortSignal));
    expect(net.stream.mock.calls.map(([id]) => id)).toEqual(["r1"]);
    expect(snapshot()).toEqual(selection);
  });
});
