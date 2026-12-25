import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@/lib/api-client";
import type { AgentCatalogPage, AgentMachine, AgentTaskSummary } from "@/lib/types";
import { canSubmit, groupSessions, loadCatalog, machineChoices, scopeSelection } from "./catalog";
import { emptySelection } from "./selection";
import { createTranscript } from "./transcript";
import { createAgentSession, type AgentSessionView } from "./use-agent-session";

const directory = { machineId: "aaaaaaaa11", harness: "codex", workspaceId: "w1" } as const;
const target = { ...directory, sessionId: "s1" };
const selection = { ...target, taskId: "r1" };
const send = { ...target, action: "send", taskId: "message", text: "问题" } as const;
const history = { ...target, action: "history", taskId: "history" } as const;
const time = "2026-12-23T10:00:00Z";
const creating: AgentTaskSummary = {
  ...directory,
  action: "create",
  state: "running",
  taskId: "r2",
  createdAt: time,
  updatedAt: time,
  lastSeq: 1,
};

function sample(): AgentSessionView {
  const machine: AgentMachine = {
    machineId: directory.machineId,
    name: "Developer Laptop",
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
        capabilities: ["create", "send", "history", "archive", "rename"],
        catalogId: "c07",
        parts: 1,
        workspaceCount: 2,
        sessionCount: 2,
      },
    ],
  };
  return {
    ...createAgentSession(1).getSnapshot(),
    selection,
    machines: [machine],
    status: "idle",
    busy: false,
    draft: "草稿",
    catalogStatus: "ready",
    catalog: {
      catalogId: "c07",
      workspaces: [
        { workspaceId: "w2", path: "/home/b/repo", available: true },
        { workspaceId: "w1", path: "/home/a/repo", available: true },
      ],
      sessions: ["w2", "w1"].map((workspaceId) => ({
        workspaceId,
        sessionId: "s1",
        title: "Review change",
        updatedAt: time,
        busy: false,
        capabilities: ["send", "history", "archive"],
      })),
    },
  };
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("agent catalog", () => {
  it.each(["完整", "重复键", "能力不一致"])("跨页合并模型：%s", async (mode) => {
    const { machines, catalog } = sample();
    const summary = { ...machines[0].harnesses[0], parts: 2 };
    const model = { key: "a", name: "Same", efforts: ["low"] };
    const page = { ...catalog!, parts: 2, modelSelection: true, models: [model] };
    vi.spyOn(api, "getAgentCatalog")
      .mockResolvedValueOnce({ ...page, part: 0, sessions: [] })
      .mockResolvedValueOnce({
        ...page,
        part: 1,
        workspaces: [],
        modelSelection: mode !== "能力不一致",
        models: mode === "能力不一致" ? [] : [{ ...model, key: mode === "完整" ? "b" : "a" }],
      });
    const result = loadCatalog(directory.machineId, summary, new AbortController().signal);
    if (mode !== "完整") await expect(result).rejects.toThrow();
    else
      await expect(result).resolves.toEqual({
        ...catalog,
        modelSelection: true,
        models: [model, { ...model, key: "b" }],
      });
  });

  it("显式空目录禁止首建、发送与跟随，不影响历史", () => {
    const view = sample();
    view.catalog = { ...view.catalog!, modelSelection: true, models: [] };
    expect(canSubmit(view, send)).toBe(false);
    expect(canSubmit(view, { ...send, followNative: true })).toBe(false);
    expect(canSubmit(view, history)).toBe(true);
    view.selection = { ...directory, taskId: null, sessionId: null };
    expect(canSubmit(view, { ...view.selection, action: "create" })).toBe(false);
  });

  it.each(["混版", "10009"])(
    "%s 时放弃未收齐的页面，重读摘要并从第 0 页拉取，失败保留旧目录并禁写",
    async (mode) => {
      const { machines, catalog } = sample();
      const machine = machines[0];
      const summary = machine.harnesses[0];
      const previous: AgentCatalogPage = { ...catalog!, part: 0, parts: 1 };
      const page = { ...previous, parts: 2, catalogId: "c08", sessions: [] };
      const next = {
        ...previous,
        catalogId: "c09",
        workspaces: [previous.workspaces[1]],
        sessions: [],
      };
      const list = vi.spyOn(api, "listAgentMachines").mockResolvedValue([machine]);
      const read = vi.spyOn(api, "getAgentCatalog").mockResolvedValueOnce(previous);
      vi.stubGlobal("window", new EventTarget());
      vi.stubGlobal("localStorage", {
        getItem: () => JSON.stringify({ ...directory, sessionId: null, taskId: null }),
        setItem: () => {},
      });
      const store = createAgentSession(9);
      const stop = store.subscribe(() => {});
      try {
        await vi.waitFor(() => expect(store.getSnapshot().catalogStatus).toBe("ready"));
        const old = store.getSnapshot().catalog;
        const stale = { ...machine, harnesses: [{ ...summary, catalogId: "c08", parts: 2 }] };
        list
          .mockResolvedValueOnce([stale])
          .mockResolvedValue([{ ...machine, harnesses: [{ ...summary, catalogId: "c09" }] }]);
        read.mockResolvedValueOnce(page);
        if (mode === "混版") read.mockResolvedValueOnce({ ...page, catalogId: "c09", part: 1 });
        else
          read.mockRejectedValueOnce(
            new ApiError(200, JSON.stringify({ error: { code: 10009, message: "变更" } })),
          );
        read.mockRejectedValueOnce(new Error("连接失败"));
        await store.refresh();
        expect(read.mock.calls.map(([q]) => [q.catalogId, q.part])).toEqual([
          ["c07", 0],
          ["c08", 0],
          ["c08", 1],
          ["c09", 0],
        ]);
        expect(store.getSnapshot().catalog).toBe(old);
        expect(store.getSnapshot().catalogStatus).toBe("error");
        expect(groupSessions(store.getSnapshot(), "a/repo")[0].canCreate).toBe(false);
        read.mockResolvedValueOnce(next);
        await store.refresh();
        expect(store.getSnapshot().catalog).toEqual({
          catalogId: "c09",
          workspaces: next.workspaces,
          sessions: [],
        });
        expect(groupSessions(store.getSnapshot(), "a/repo")[0].canCreate).toBe(true);
      } finally {
        stop();
      }
    },
  );

  it("同名设备按 ID 选中，在线优先，过滤后仍显示短 ID，离线不能切换", () => {
    const { machines } = sample();
    const offline = { ...machines[0], machineId: "bbbbbbbb22", online: false };
    const choices = machineChoices([offline, ...machines], "laptop");
    expect(choices.map((c) => c.machine.machineId)).toEqual(["aaaaaaaa11", "bbbbbbbb22"]);
    expect(choices.map((c) => c.label)).toEqual([
      "Developer Laptop · aaaaaaaa",
      "Developer Laptop · bbbbbbbb",
    ]);
    expect(machineChoices([offline, ...machines], "bbbbbb")[0].label).toBe(
      "Developer Laptop · bbbbbbbb",
    );
    expect(scopeSelection(selection, offline)).toBeNull();
    expect(scopeSelection(selection, offline, "codex")).toBeNull();
  });

  it("重选保留原定位，切换设备或工具只清空下级", () => {
    const machine = sample().machines[0];
    machine.harnesses.push({ ...machine.harnesses[0], harness: "pi" });
    expect(scopeSelection(selection, machine)).toBe(selection);
    expect(scopeSelection(selection, machine, "codex")).toBe(selection);
    expect(scopeSelection(selection, machine, "pi")).toEqual({
      ...emptySelection,
      machineId: "aaaaaaaa11",
      harness: "pi",
    });
    expect(scopeSelection(selection, { ...machine, machineId: "m2" })).toEqual({
      ...emptySelection,
      machineId: "m2",
    });
  });

  it("同名设备短 ID 撞前缀时显示足以区分的字符", () => {
    const machine = sample().machines[0];
    const labels = machineChoices([machine, { ...machine, machineId: "aaaaaaaa22" }]).map(
      (c) => c.label,
    );
    expect(labels[0]).not.toBe(labels[1]);
  });

  it("机器摘要先收到 bound 时也只显示一条，旧的未绑定状态不得覆盖", () => {
    const view = sample();
    view.selection = { ...directory, sessionId: null, taskId: "r2" };
    view.busy = true;
    view.task = creating;
    view.machines[0].activeTasks = [{ ...creating, sessionId: "s1" }];
    const rows = groupSessions(view, "a/repo")[0].rows;
    expect(rows).toHaveLength(1);
    expect(rows[0].selection.sessionId).toBe("s1");
  });

  it("同名目录显示父路径，按路径和原始标题检索，原生 ID 相同仍定位不同目录", () => {
    const view = sample();
    const a = groupSessions(view, "a/repo");
    const b = groupSessions(view, "B/repo");
    expect(a).toHaveLength(1);
    expect(b).toHaveLength(1);
    expect(a[0].label).toContain("a/repo");
    expect(b[0].label).toContain("b/repo");
    expect(a[0].rows[0].selection).toMatchObject(target);
    expect(b[0].rows[0].selection).toMatchObject({ ...target, workspaceId: "w2" });
    expect(groupSessions(view, "CHANGE")).toHaveLength(2);
    expect(groupSessions(view, "none")).toEqual([]);
  });

  it("按最近活动排序，时间相同按 ID，目录无会话仍可供新建", () => {
    const view = sample();
    expect(groupSessions(view, "").map((g) => g.workspaceId)).toEqual(["w1", "w2"]);
    const catalog = view.catalog!;
    catalog.workspaces.push({ workspaceId: "w3", path: "/empty", available: true });
    catalog.sessions.push(
      ...["s3", "s2"].map((sessionId) => ({
        ...catalog.sessions[0],
        sessionId,
        updatedAt: "2026-12-23T09:00:01-02:00",
      })),
    );
    const groups = groupSessions(view, "");
    expect(groups.map((g) => g.workspaceId)).toEqual(["w2", "w1", "w3"]);
    expect(groups[0].rows.map((r) => r.selection.sessionId)).toEqual(["s2", "s3", "s1"]);
    expect(groups[2].rows).toEqual([]);
    expect(catalog.sessions[0].sessionId).toBe("s1");
  });

  it("新浏览器在清单外也可按原任务选择未绑定会话，只展示本机本工具的活动生成", () => {
    const view = sample();
    view.selection = { ...emptySelection, machineId: "aaaaaaaa11", harness: "codex" };
    view.machines[0].activeTasks = [
      creating,
      { ...creating, taskId: "r3", machineId: "foreign" },
      { ...creating, taskId: "r4", harness: "pi" },
      { ...creating, taskId: "r5", state: "failed" },
      { ...creating, taskId: "r6", workspaceId: "w3", sessionId: "s4" },
    ];
    const rows = groupSessions(view, "").flatMap((g) => g.rows);
    expect(rows).toHaveLength(4);
    expect(rows.map((r) => r.selection)).toContainEqual({
      ...directory,
      taskId: "r2",
      sessionId: null,
    });
    expect(rows.map((r) => r.selection)).toContainEqual({
      ...directory,
      workspaceId: "w3",
      taskId: "r6",
      sessionId: "s4",
    });
  });

  it("新建提交先按定位显示，bound 后和滞后的摘要、原生行合并", () => {
    const view = sample();
    view.selection = { ...directory, sessionId: null, taskId: "r2" };
    view.status = "posting";
    view.busy = true;
    expect(groupSessions(view, "a/repo")[0].rows.map((r) => r.selection)).toContainEqual(
      view.selection,
    );
    view.task = creating;
    view.machines[0].activeTasks = [creating];
    expect(groupSessions(view, "a/repo")[0].rows).toHaveLength(2);
    view.selection = { ...view.selection, sessionId: "s1" };
    const rows = groupSessions(view, "a/repo")[0].rows;
    expect(rows).toHaveLength(1);
    expect(rows[0].session?.sessionId).toBe("s1");
    expect(rows[0].task?.taskId).toBe("r2");
  });

  it("当前任务终态不被旧活动摘要重新显示为运行中，失败且未绑定时不显示创建中的行", () => {
    const view = sample();
    view.selection = { ...directory, sessionId: null, taskId: creating.taskId };
    view.task = creating;
    view.machines[0].activeTasks = [creating];
    view.transcript = { ...createTranscript(creating), terminal: true, reason: "interrupted" };
    expect(groupSessions(view, "a/repo")[0].rows).toHaveLength(1);
    view.selection = { ...view.selection, sessionId: "s1" };
    const rows = groupSessions(view, "a/repo")[0].rows;
    expect(rows).toHaveLength(1);
    expect(rows[0].task).toBeUndefined();
  });

  it("只在当前清单、可用目录和 create 能力同时满足时允许新建，不重发未绑定创建", () => {
    const view = sample();
    const create = { ...directory, taskId: "new", action: "create", text: "首条" } as const;
    expect(groupSessions(view, "b/repo")[0].canCreate).toBe(true);
    expect(canSubmit(view, create)).toBe(false);
    view.selection = { ...directory, taskId: null, sessionId: null };
    expect(canSubmit(view, create)).toBe(true);
    view.selection = { ...view.selection, taskId: "r2" };
    expect(canSubmit(view, create)).toBe(false);
    view.catalog!.workspaces[0].available = false;
    expect(groupSessions(view, "b/repo")[0].canCreate).toBe(false);
    view.machines[0].harnesses[0].capabilities = ["history"];
    expect(groupSessions(view, "a/repo")[0].canCreate).toBe(false);
  });

  it("离线、清单未确认或工具异常时禁止任何本机请求", () => {
    for (const change of [
      (v: AgentSessionView) => {
        v.machines[0].online = false;
      },
      (v: AgentSessionView) => {
        v.catalogStatus = "error";
      },
      (v: AgentSessionView) => {
        v.catalogStatus = "loading";
      },
      (v: AgentSessionView) => {
        v.catalog!.catalogId = "c08";
      },
      (v: AgentSessionView) => {
        v.machines[0].harnesses[0].status = "degraded";
      },
      (v: AgentSessionView) => {
        v.machines[0].harnesses[0].status = "missing";
      },
    ]) {
      const view = sample();
      change(view);
      expect(canSubmit(view, send)).toBe(false);
      expect(canSubmit(view, history)).toBe(false);
      expect(groupSessions(view, "a/repo")[0].canCreate).toBe(false);
    }
  });

  it("会话能力与工具取交集，目录不可用或外部占用只允许安全 history", () => {
    const view = sample();
    const row = view.catalog!.sessions[1];
    expect(canSubmit(view, send)).toBe(true);
    expect(canSubmit(view, { ...target, action: "rename", taskId: "r", title: "new" })).toBe(false);
    row.busy = true;
    expect(canSubmit(view, send)).toBe(false);
    expect(canSubmit(view, history)).toBe(true);
    row.busy = false;
    view.catalog!.workspaces[1].available = false;
    expect(canSubmit(view, send)).toBe(false);
    expect(canSubmit(view, history)).toBe(true);
    view.machines[0].harnesses[0].capabilities = ["send"];
    expect(canSubmit(view, history)).toBe(false);
    view.catalog!.workspaces[1].available = true;
    row.capabilities = [];
    expect(canSubmit(view, send)).toBe(false);
  });

  it("当前任务排他，另一目录的同名行可以独立管理", () => {
    const view = sample();
    view.machines[0].activeTasks = [{ ...creating, sessionId: "s1" }];
    expect(canSubmit(view, send)).toBe(false);
    expect(canSubmit(view, history)).toBe(false);
    expect(canSubmit(view, { ...target, action: "archive", taskId: "r", workspaceId: "w2" })).toBe(
      true,
    );
    view.machines[0].activeTasks = [];
    view.busy = true;
    expect(canSubmit(view, send)).toBe(false);
    expect(canSubmit(view, { ...target, action: "archive", taskId: "r" })).toBe(false);
  });
});
