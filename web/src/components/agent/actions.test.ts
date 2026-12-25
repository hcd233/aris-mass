import { onTestFinished, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@/lib/api-client";
import type { AgentCatalogPage, AgentMachine, AgentSelection, AgentTaskSummary } from "@/lib/types";
import { buildTask, canSend, isSubmitKey, validTitle } from "./actions";
import { canSubmit } from "./catalog";
import { createAgentSession } from "./use-agent-session";

const directory = { machineId: "m", harness: "codex", workspaceId: "w" } as const;
const fresh = { ...directory, sessionId: null, taskId: null };
const current = { ...fresh, sessionId: "s", taskId: "last" };
const other = { ...fresh, workspaceId: "other", sessionId: "s" };
const taskId = "4ee6dd6e-eca2-48aa-9068-87fa667a0340";
const now = "2026-12-23T11:30:00Z";

const archived: AgentTaskSummary = {
  ...other,
  taskId,
  action: "archive",
  state: "succeeded",
  lastSeq: 1,
  createdAt: now,
  updatedAt: now,
};

function open(withHistory = false) {
  vi.useFakeTimers();
  const machine: AgentMachine = {
    machineId: "m",
    name: "Laptop",
    os: "darwin",
    arch: "arm64",
    version: "1",
    online: true,
    lastSeenAt: now,
    activeTasks: [],
    harnesses: [
      {
        harness: "codex",
        version: "1",
        status: "ready",
        catalogId: "c",
        capabilities: ["create", "send", "rename", "archive"],
        parts: 1,
        workspaceCount: 2,
        sessionCount: 2,
      },
    ],
  };
  const catalog: AgentCatalogPage = {
    catalogId: "c",
    part: 0,
    parts: 1,
    workspaces: ["w", "other"].map((workspaceId) => ({
      workspaceId,
      path: "/" + workspaceId,
      available: true,
    })),
    sessions: ["w", "other"].map((workspaceId) => ({
      workspaceId,
      sessionId: "s",
      title: "原名",
      updatedAt: now,
      busy: false,
      capabilities: ["send", "rename", "archive"],
    })),
  };
  if (withHistory) {
    machine.harnesses[0].capabilities.push("history");
    catalog.sessions[0].capabilities.push("history");
  }
  vi.stubGlobal("window", new EventTarget());
  vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {} });
  const list = vi
    .spyOn(api, "listAgentMachines")
    .mockResolvedValue([machine, { ...machine, machineId: "m2" }]);
  const page = vi.spyOn(api, "getAgentCatalog").mockResolvedValue(catalog);
  vi.spyOn(api, "getLatestAgentTask").mockResolvedValue(null);
  const post = vi
    .spyOn(api, "submitAgentTask")
    .mockImplementation(async (input): Promise<AgentTaskSummary> => ({
      ...input,
      state: "queued",
      lastSeq: 0,
      createdAt: now,
      updatedAt: now,
    }));
  const stream = vi.spyOn(api, "streamAgentTask").mockImplementation(async function* (id) {
    yield { type: "done", sessionId: "s", taskId: id, seq: 1 };
  });
  const poll = vi.spyOn(api, "getAgentTask");
  const store = createAgentSession(3);
  const stop = store.subscribe(() => {});
  onTestFinished(() => {
    stop();
    vi.restoreAllMocks();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });
  async function select(target: AgentSelection = current) {
    await vi.advanceTimersByTimeAsync(0);
    store.getSnapshot().select(target);
    await vi.advanceTimersByTimeAsync(0);
  }
  function publish(catalogId: string, sessions = catalog.sessions) {
    list.mockResolvedValue([{ ...machine, harnesses: [{ ...machine.harnesses[0], catalogId }] }]);
    page.mockResolvedValue({ ...catalog, catalogId, sessions });
  }
  return { view: store.getSnapshot, select, post, poll, stream, list, publish };
}

describe("agent actions", () => {
  it.each(["target_changed", "history_changed"] as const)(
    "其他行 %s 后旧清单不能再写，切换设备不串行，新清单复核后再开放",
    async (reason) => {
      const { view, select, poll, post, publish } = open();
      await select();
      view().setDraft("A 草稿");
      const previous = view();
      const rename = buildTask(other, { action: "rename", title: "新标题" }, taskId);
      poll.mockResolvedValueOnce({ ...archived, action: "rename", state: "failed", reason });
      const rejected = expect(view().submit(rename)).rejects.toThrow(reason);
      await vi.advanceTimersByTimeAsync(1000);
      await rejected;
      expect(canSubmit(view(), rename)).toBe(false);
      await expect(view().submit({ ...rename, taskId: crypto.randomUUID() })).rejects.toThrow();
      expect(post).toHaveBeenCalledTimes(1);
      expect(view().reason).toBeNull();
      expect(view().status).toBe(previous.status);
      expect(view().draft).toBe("A 草稿");
      expect(canSend(view())).toBe(true);
      await view().refresh();
      expect(canSubmit(view(), rename)).toBe(false);
      await select({ ...other, machineId: "m2" });
      expect(canSubmit(view(), { ...rename, machineId: "m2" })).toBe(true);
      await select();
      expect(canSubmit(view(), rename)).toBe(false);
      publish("c2");
      await view().refresh();
      expect(canSubmit(view(), rename)).toBe(true);
    },
  );

  it.each(["断线", "查无任务", "切换机器", "归档行已消失"])(
    "另一行归档核实时%s，当前目标仍能刷新、发送，不重发归档",
    async (mode) => {
      const { view, select, poll, post, list, publish } = open();
      await select();
      const request = buildTask(other, { action: "archive" }, taskId);
      const missing = new ApiError(
        200,
        JSON.stringify({ error: { code: 10003, message: "找不到任务" } }),
      );
      poll
        .mockRejectedValueOnce(new Error("offline"))
        .mockRejectedValue(mode === "断线" ? new Error("offline") : missing);
      const failure = expect(view().submit(request)).rejects.toThrow("offline");
      await vi.advanceTimersByTimeAsync(1000);
      await failure;
      if (mode === "切换机器") await select({ ...other, machineId: "m2" });
      if (mode === "归档行已消失") publish("c2", view().catalog!.sessions.slice(0, 1));
      view().setDraft("A 草稿");
      const selected = view().selection;
      list.mockClear();
      await view().refresh();
      expect(list).toHaveBeenCalled();
      expect(view().catalogStatus).toBe("ready");
      expect(view().selection).toEqual(selected);
      expect(view().busy).toBe(false);
      expect(view().status).not.toBe("inspect");
      expect(canSubmit(view(), request)).toBe(false);
      if (mode === "归档行已消失") expect(view().catalog?.sessions).toHaveLength(1);
      expect(canSend(view())).toBe(true);
      await view().submit(
        buildTask(selected, { action: "send", text: view().draft }, crypto.randomUUID()),
      );
      expect(post.mock.calls.map(([input]) => input.action)).toEqual(["archive", "send"]);
      expect(poll.mock.calls.every(([id]) => id === taskId)).toBe(true);
    },
  );

  it("另一行的核实尚未返回时，当前会话仍可刷新", async () => {
    const { view, select, poll, list } = open();
    await select();
    const pending = Promise.withResolvers<AgentTaskSummary>();
    poll.mockRejectedValueOnce(new Error("offline")).mockReturnValueOnce(pending.promise);
    const failed = expect(
      view().submit(buildTask(other, { action: "archive" }, taskId)),
    ).rejects.toThrow("offline");
    await vi.advanceTimersByTimeAsync(1000);
    await failed;
    list.mockClear();
    const refreshing = view().refresh();
    await vi.advanceTimersByTimeAsync(0);
    const readCount = list.mock.calls.length;
    pending.resolve(archived);
    await refreshing;
    await vi.advanceTimersByTimeAsync(0);
    expect(readCount).toBe(1);
    expect(view().catalog?.sessions).toHaveLength(1);
  });

  it("当前目标归档查无任务时仍需人工核对，确认前不可写入", async () => {
    const { view, select, poll, post } = open();
    await select();
    post.mockRejectedValueOnce(new Error("offline"));
    poll.mockRejectedValue(
      new ApiError(200, JSON.stringify({ error: { code: 10003, message: "找不到任务" } })),
    );
    await expect(
      view().submit(buildTask(current, { action: "archive" }, taskId)),
    ).rejects.toThrow();
    await view().refresh();
    expect(view().status).toBe("inspect");
    expect(view().busy).toBe(true);
    view().acknowledge();
    await vi.advanceTimersByTimeAsync(0);
    expect(view().busy).toBe(false);
    expect(post).toHaveBeenCalledTimes(1);
  });

  it("另一行仍在等待归档时，当前行的明确拒绝不会变成待核实", async () => {
    const { view, select, poll, stream } = open();
    await select();
    poll.mockResolvedValue(archived);
    const archive = view().submit(buildTask(other, { action: "archive" }, taskId));
    await vi.advanceTimersByTimeAsync(0);
    stream.mockImplementationOnce(async function* (taskId) {
      yield { taskId, seq: 1, type: "error", reason: "approval_required" };
    });
    await expect(
      view().submit(buildTask(current, { action: "rename", title: "新标题" }, crypto.randomUUID())),
    ).rejects.toThrow("approval_required");
    const rejected = view();
    await vi.advanceTimersByTimeAsync(1000);
    await archive;
    expect(rejected.reason).toBe("approval_required");
    expect(rejected.busy).toBe(false);
  });

  it("重命名以本机回读确认的名称为准", async () => {
    const { view, select, stream } = open();
    await select();
    stream.mockImplementationOnce(async function* (taskId) {
      yield { taskId, seq: 1, type: "done", sessionId: "s", title: "已确认标题" };
    });
    await view().submit(buildTask(current, { action: "rename", title: "输入标题" }, taskId));
    expect(view().catalog?.sessions[0].title).toBe("已确认标题");
  });

  it("归档另一行的摘要查询断开时保留任务 ID，刷新只核对原任务", async () => {
    const { view, select, post, poll } = open();
    await select();
    view().setDraft("草稿");
    const task = buildTask(other, { action: "archive" }, taskId);
    poll.mockRejectedValueOnce(new Error("offline")).mockResolvedValue(archived);
    const failed = expect(view().submit(task)).rejects.toThrow("offline");
    await vi.advanceTimersByTimeAsync(1000);
    await failed;
    expect(view().catalog?.sessions).toHaveLength(2);
    const repeated = view()
      .submit({ ...task, taskId: crypto.randomUUID() })
      .catch(() => {});
    expect(post).toHaveBeenCalledTimes(1);
    await repeated;
    await view().refresh();
    expect(poll.mock.calls.map(([id]) => id)).toEqual([taskId, taskId]);
    expect(view().catalog?.sessions.map((s) => s.workspaceId)).toEqual(["w"]);
    expect(view().draft).toBe("草稿");
  });

  it("本机分支已变化时禁写，手动刷新并成功重读最新历史后恢复", async () => {
    const { view, select, stream, post } = open(true);
    stream
      .mockImplementationOnce(async function* (taskId) {
        yield { taskId, seq: 1, type: "error", reason: "history_changed" };
      })
      .mockImplementationOnce(async function* (taskId) {
        yield { taskId, seq: 1, type: "history", messages: [], before: null };
        yield { taskId, seq: 2, type: "done", sessionId: "s" };
      });
    await select();
    view().setDraft("草稿");
    expect(view().reason).toBe("history_changed");
    expect(canSend(view())).toBe(false);
    expect(canSubmit(view(), buildTask(current, { action: "archive" }, taskId))).toBe(false);
    await view().refresh();
    await vi.advanceTimersByTimeAsync(0);
    expect(post.mock.calls.map(([input]) => input.action)).toEqual(["history", "history"]);
    expect(view().reason).toBeNull();
    expect(canSend(view())).toBe(true);
  });

  it("目录新建只选择，首条消息保留原文，提交后尚未绑定的任务不能再新建", async () => {
    const { view, select, post } = open();
    await select(fresh);
    expect(post).not.toHaveBeenCalled();
    const text = "  第一行\n  第二行\n";
    view().setDraft(text);
    expect(canSend(view())).toBe(true);
    const input = buildTask(view().selection, { action: "create", text }, taskId);
    expect(input).toStrictEqual({ ...directory, taskId, action: "create", text });
    expect(() =>
      buildTask({ ...fresh, taskId: "pending" }, { action: "create", text }, taskId),
    ).toThrow();
    expect(() => buildTask(current, { action: "create", text }, taskId)).toThrow();
    expect(() => buildTask(fresh, { action: "send", text }, taskId)).toThrow();
  });

  it("只为生成请求附加明确的模型或跟随设置", () => {
    const choice = { modelKey: "b", effort: "xhigh" };
    expect(buildTask(fresh, { action: "create", text: "ask" }, taskId, choice)).toStrictEqual({
      ...directory,
      taskId,
      action: "create",
      text: "ask",
      modelKey: "b",
      effort: "xhigh",
    });
    expect(
      buildTask(current, { action: "send", text: "ask" }, taskId, { followNative: true }),
    ).toStrictEqual({
      ...current,
      taskId,
      action: "send",
      text: "ask",
      followNative: true,
    });
    for (const action of ["history", "rename", "archive"] as const) {
      expect(buildTask(current, { action, title: "title" }, taskId, choice)).not.toHaveProperty(
        "modelKey",
      );
    }
  });

  it("组合输入、Shift+Enter 和 Esc 不触发提交", () => {
    const enter = {
      key: "Enter",
      shiftKey: false,
      nativeEvent: { isComposing: false, keyCode: 13 },
    };
    expect(isSubmitKey(enter)).toBe(true);
    expect(isSubmitKey({ ...enter, key: "Escape" })).toBe(false);
    expect(isSubmitKey({ ...enter, shiftKey: true })).toBe(false);
    expect(isSubmitKey({ ...enter, nativeEvent: { isComposing: true, keyCode: 13 } })).toBe(false);
    expect(isSubmitKey({ ...enter, nativeEvent: { isComposing: false, keyCode: 229 } })).toBe(
      false,
    );
  });

  it("按 UTF-8 字节限制 64 KiB，拒绝空白、忙碌和未选目标", async () => {
    const { view, select, post } = open();
    expect(canSend({ ...view(), draft: "不可发" })).toBe(false);
    await select();
    const text = "😀".repeat(16384);
    view().setDraft(text);
    expect(canSend(view())).toBe(true);
    expect(buildTask(current, { action: "send", text }, taskId)).toStrictEqual({
      ...current,
      taskId,
      action: "send",
      text,
    });
    expect(canSend({ ...view(), busy: true })).toBe(false);
    for (const invalid of [" \n　", text + "a"]) {
      view().setDraft(invalid);
      expect(canSend(view())).toBe(false);
      expect(() => buildTask(current, { action: "send", text: invalid }, taskId)).toThrow();
    }
    expect(post).not.toHaveBeenCalled();
  });

  it("标题按 Unicode 码点计数，拒绝空白、原名、控制字符和超长标题", () => {
    const title = "🌏".repeat(120);
    for (const invalid of [" \u3000", " 原名 ", "新\u0085标题", "标题\n", title + "字"]) {
      expect(validTitle(invalid, "原名")).toBe(false);
    }
    expect(validTitle(" " + title, "原名")).toBe(true);
    expect(buildTask(other, { action: "rename", title: " " + title }, taskId)).toStrictEqual({
      ...other,
      taskId,
      action: "rename",
      title,
    });
    expect(() => buildTask(other, { action: "rename", title: "\t" }, taskId)).toThrow();
    expect(
      buildTask(fresh, { action: "create", text: "正文", title: "  标题 " }, taskId),
    ).toStrictEqual({
      ...directory,
      taskId,
      action: "create",
      text: "正文",
      title: "标题",
    });
  });

  it("翻页保留原始游标，归档请求只携带目标 ID", () => {
    expect(buildTask(current, { action: "history", before: "cursor-1" }, taskId)).toStrictEqual({
      ...current,
      taskId,
      action: "history",
      before: "cursor-1",
    });
    expect(buildTask(other, { action: "archive" }, taskId)).toStrictEqual({
      ...other,
      taskId,
      action: "archive",
    });
    expect(() =>
      buildTask({ ...other, workspaceId: null }, { action: "archive" }, taskId),
    ).toThrow();
  });

  it("其他目录同 ID 的改名与归档只读摘要，成功才改清单，归档当前会话才清空草稿和定位", async () => {
    const { view, select, post, poll, stream } = open();
    await select();
    const previous = view().selection;
    view().setDraft("下一条");
    const failed = buildTask(other, { action: "rename", title: "  新名 " }, taskId);
    poll.mockResolvedValueOnce({
      ...failed,
      action: "rename",
      sessionId: "s",
      state: "failed",
      reason: "busy",
      lastSeq: 1,
      createdAt: now,
      updatedAt: now,
    });
    const failure = expect(view().submit(failed)).rejects.toThrow("busy");
    await vi.advanceTimersByTimeAsync(1000);
    await failure;
    expect(post.mock.calls[0][0]).toMatchObject({
      ...other,
      taskId,
      action: "rename",
      title: "新名",
    });
    expect(view().catalog?.sessions[1].title).toBe("原名");
    const archiveId = crypto.randomUUID();
    poll.mockResolvedValueOnce({ ...archived, taskId: archiveId });
    const archive = view().submit(buildTask(other, { action: "archive" }, archiveId));
    expect(view().catalog?.sessions).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(1000);
    await archive;
    expect(view().catalog?.sessions.map((s) => s.workspaceId)).toEqual(["w"]);
    expect(view().selection).toEqual(previous);
    expect(view().draft).toBe("下一条");
    expect(stream).not.toHaveBeenCalled();
    await view().submit(buildTask(previous, { action: "archive" }, crypto.randomUUID()));
    expect(view().selection).toEqual({ ...fresh, workspaceId: null });
    expect(view().draft).toBe("");
    expect(view().transcript).toBeNull();
  });
});
