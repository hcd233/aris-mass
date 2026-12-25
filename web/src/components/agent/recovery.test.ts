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
import { canSubmit } from "./catalog";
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
  for (const [name, value] of net.storage) {
    if (!name.startsWith(prefix)) continue;
    expect(name).toBe(prefix + value);
    pendingTaskIds.push(value);
  }
  if (selection) expect(selection).not.toHaveProperty("pendingTaskIds");
  return pendingTaskIds.length ? { ...selection, pendingTaskIds } : selection;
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

  it("另一浏览器完成的新任务在离线时优先，latest 为空时不回退旧任务", async () => {
    net.list.mockResolvedValue([{ ...machine, online: false }]);
    net.latest.mockResolvedValueOnce({ ...task, taskId: "r2", state: "succeeded", lastSeq: 5 });
    const { view, stop } = open(selection);
    await tick();
    expect(net.stream).toHaveBeenCalledWith("r2", 0, expect.any(AbortSignal));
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
    expect(saved).toEqual({ ...selection, pendingTaskIds: ["r1"] });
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
    expect(net.stream).toHaveBeenCalledWith("r2", 0, expect.any(AbortSignal));
    expect(net.post).toHaveBeenCalledTimes(1);
  });

  it("待核实的创建关页后先按 ID 查证，绑定后原位保存选择", async () => {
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
    expect(net.get.mock.invocationCallOrder[0]).toBeLessThan(net.list.mock.invocationCallOrder[0]);
    expect(net.stream).toHaveBeenCalledWith("r1", 0, expect.any(AbortSignal));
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
      expect(snapshot()).toEqual(saved);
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
    expect(snapshot()).toEqual({ ...selection, pendingTaskIds: ["op"] });
    view().reconnect();
    await tick();
    expect(view().status).not.toBe("inspect");
    expect(view().busy).toBe(false);
    view().acknowledge();
    expect(snapshot()).toEqual({ ...selection, pendingTaskIds: ["op"] });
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
    view().reconnect();
    await tick();
    expect(net.get.mock.calls.map(([id]) => id)).toEqual(["page2", "page2"]);
    expect(view().transcript?.history.map((m) => m.messageId)).toEqual(["h1", "h2"]);
    expect(net.post).toHaveBeenCalledTimes(2);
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

  it("没有原窗口时，离线重开按最新生成回放，不能显示旧的 history 页", async () => {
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
    const { view } = open();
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
    expect(saved).toEqual({ ...directory, sessionId: null, taskId: "r1", pendingTaskIds: ["r1"] });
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
    expect(saved).toEqual({ ...target, taskId: null, pendingTaskIds: ["op"] });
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
    expect(snapshot()).toEqual({ ...target, taskId: null, pendingTaskIds: ["op"] });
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
    expect(saved).toEqual({ ...selection, pendingTaskIds: ["op"] });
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
    expect(snapshot()).toEqual({ ...selection, pendingTaskIds: ["r1"] });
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
