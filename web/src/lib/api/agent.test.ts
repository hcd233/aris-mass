import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api-client";
import { saveTokens } from "../token-store";
import type { AgentEvent, AgentTarget, AgentTaskSummary } from "../types";

const fetchMock = vi.fn<typeof fetch>();
const target = {
  machineId: "mac01",
  harness: "codex",
  workspaceId: "w01",
  sessionId: "af".repeat(32),
} as const satisfies AgentTarget;
const time = "2026-12-23T15:00:01Z";
const task: AgentTaskSummary = {
  ...target,
  taskId: "r01",
  action: "send",
  state: "running",
  lastSeq: 3,
  createdAt: time,
  updatedAt: time,
};
const delta = { taskId: "r01", seq: 3, type: "delta", messageId: "a1", text: "重连时" };
const signal = new AbortController().signal;
const encoder = new TextEncoder();

function stream(body: string | ReadableStream<Uint8Array>) {
  return new Response(body, { headers: { "Content-Type": "application/x-ndjson; charset=utf-8" } });
}

function openStream(bytes: Uint8Array) {
  const cancel = vi.fn();
  const body = new ReadableStream({
    start(controller) {
      controller.enqueue(bytes);
    },
    cancel,
  });
  fetchMock.mockResolvedValueOnce(stream(body));
  return { body, cancel };
}

it("Agent 断流归本轮、重连不沿用，原生失败只是合法事件", async () => {
  const ids = ["11111111-1111-4111-8111-111111111111", "22222222-2222-4222-9222-222222222222"];
  for (const id of ids) {
    const res = stream("incomplete");
    res.headers.set("X-Trace-Id", id);
    fetchMock.mockResolvedValueOnce(res);
    await expect(read()).rejects.toMatchObject({ traceId: id });
  }
  const event = { taskId: "r01", seq: 1, type: "error", reason: "native_error" };
  const res = stream(JSON.stringify(event) + "\n");
  res.headers.set("X-Trace-Id", ids[0]);
  fetchMock.mockResolvedValueOnce(res);
  await expect(read()).resolves.toEqual([event]);
});

it("独立传递握手编号而不向事件写入请求信息", async () => {
  const id = "11111111-1111-4111-8111-111111111111";
  const event = { taskId: "r01", seq: 3, type: "error", reason: "native_error" };
  const res = stream(JSON.stringify(event) + "\n");
  res.headers.set("X-Trace-Id", id);
  fetchMock.mockResolvedValueOnce(res);
  const handshake = vi.fn();
  const iter = api.streamAgentTask("r01", 0, signal, handshake);
  for await (const entry of iter) expect(entry).toEqual(event);
  expect(handshake).toHaveBeenCalledWith(id);
});

async function read(after = 0, events: AgentEvent[] = []) {
  for await (const event of api.streamAgentTask("r01", after, signal)) events.push(event);
  return events;
}

beforeEach(() => {
  const data = new Map<string, string>([["locale", "zh"]]);
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => data.set(k, v),
    removeItem: (k: string) => data.delete(k),
  });
  vi.stubGlobal("window", new EventTarget());
  vi.stubGlobal("fetch", fetchMock.mockReset());
  saveTokens({ accessToken: "old", refreshToken: "refresh" });
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("agent wire v2", () => {
  const request = { ...target, taskId: "r01", text: "问题" };
  const tool = { id: "p", type: "tool", callId: "c", name: "read", phase: "finished" };
  const part = { type: "part", messageId: "a1", op: "put", part: tool };
  const message = { messageId: "a1", role: "assistant", createdAt: time, parts: [tool] };
  const history = { type: "history", messages: [message], before: null };
  const model = {
    key: "B",
    name: "B model",
    provider: "P",
    efforts: ["high"],
    defaultEffort: "high",
  };
  const session = {
    workspaceId: "w01",
    sessionId: target.sessionId,
    title: "标题",
    updatedAt: time,
    busy: false,
    capabilities: ["history"],
    modelKey: "B",
    effort: "high",
  };
  const page = {
    catalogId: "c",
    part: 0,
    parts: 1,
    workspaces: [],
    sessions: [session],
    modelSelection: true,
    models: [model],
  };

  it.each([
    { action: "create", modelKey: "B", effort: "high" },
    { action: "send", modelKey: "B" },
    { action: "send", followNative: true },
  ] as const)("生成任务只提交合法的模型选择 %j", async (choice) => {
    const input = {
      ...request,
      ...choice,
      provider: "override",
      model: "raw",
      rpc: { tool: true },
      parts: [tool],
    };
    fetchMock.mockResolvedValueOnce(Response.json({ task }));
    await api.submitAgentTask(input, signal);
    expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).toEqual({
      ...request,
      sessionId: choice.action === "send" ? target.sessionId : undefined,
      ...choice,
    });
  });

  it.each([
    { action: "send", effort: "high" },
    { action: "create", modelKey: "B", followNative: true },
    { action: "create", modelKey: "" },
    { action: "send", modelKey: { key: "B" } },
    { action: "send", modelKey: "B", effort: "bad/level" },
    { action: "send", followNative: false },
    { action: "history", modelKey: "B" },
    { action: "rename", title: "新标题", effort: "high" },
    { action: "archive", followNative: true },
  ])("非法设置不得静默降级或发出请求 %j", async (choice) => {
    const input = { ...request, ...choice } as unknown as Parameters<typeof api.submitAgentTask>[0];
    await expect(api.submitAgentTask(input, signal)).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("保留明确空目录、无档位和失效会话设置，拒绝非法模型或注入配置", async () => {
    const get = (fields: object) => {
      fetchMock.mockResolvedValueOnce(Response.json({ ...page, ...fields }));
      return api.getAgentCatalog({ ...target, catalogId: "c", part: 0 }, signal);
    };
    await expect(get({})).resolves.toEqual(page);
    await expect(get({ models: [] })).resolves.toMatchObject({
      modelSelection: true,
      sessions: [session],
    });
    const confirmed = { ...session, effort: undefined, nativeEffort: true };
    await expect(get({ sessions: [confirmed] })).resolves.toMatchObject({
      sessions: [{ modelKey: "B", nativeEffort: true }],
    });
    for (const invalid of [
      { ...session, nativeEffort: true },
      { ...confirmed, modelKey: undefined },
      { ...confirmed, nativeEffort: false },
      { ...confirmed, nativeEffort: null },
      { ...confirmed, followNative: true },
    ])
      await expect(get({ sessions: [invalid] })).rejects.toThrow();
    const simple = { key: "A", name: model.name, efforts: [] };
    await expect(get({ models: [model, simple] })).resolves.toMatchObject({
      models: [model, simple],
    });
    for (const fields of [
      { models: [model, model] },
      { modelSelection: false },
      { models: null },
      { sessions: [{ ...session, followNative: true }] },
      { sessions: [{ ...session, modelKey: undefined }] },
      ...[
        { config: {} },
        { provider: "https://example.org" },
        { efforts: null },
        { efforts: ["high", "high"] },
        { defaultEffort: "medium" },
      ].map((value) => ({ models: [{ ...model, ...value }] })),
    ])
      await expect(get(fields)).rejects.toThrow();
  });

  it("解出纯块历史、工具空结果、思考摘要与终态改派", async () => {
    const reasoning = { type: "reasoning", id: "r", text: "摘要", summary: true, truncated: true };
    const events = [
      history,
      { ...part, op: "append", part: reasoning },
      { ...part, part: { ...tool, input: "", output: "", redacted: true } },
      { type: "done", sessionId: target.sessionId, routedModel: "C" },
      { type: "error", reason: "interrupted", routedModel: "D" },
    ].map((e, i) => ({ ...e, seq: i + 1, taskId: "r01" }));
    fetchMock.mockResolvedValueOnce(stream(events.map((e) => JSON.stringify(e) + "\n").join("")));
    await expect(read()).resolves.toEqual(events);
  });

  it.each([
    { ...delta, part: tool },
    { ...delta, routedModel: "C" },
    { ...delta, signature: "private" },
    { type: "user", messageId: "u", text: "问题", createdAt: time, parts: [tool] },
    { type: "done", sessionId: target.sessionId, routedModel: "https://example.org" },
    { ...history, messages: [{ ...message, text: "混合" }] },
    { ...history, messages: [{ ...message, parts: [] }] },
    { ...history, messages: [{ ...message, role: "user" }] },
    { ...history, messages: [{ ...message, parts: [tool, tool] }] },
    { ...history, messages: [message, message] },
    { ...part, text: "混合" },
    { ...part, op: "append" },
    { ...part, op: "replace" },
    ...[
      { input: null },
      { output: {} },
      { phase: "started", output: "" },
      { name: "bad name" },
      { summary: false },
      { details: {} },
      { text: "正文" },
      { phase: "interrupted" },
    ].map((fields) => ({ ...part, part: { ...tool, ...fields } })),
    { ...part, part: { type: "text", id: "p", text: "正文", truncated: false } },
    { ...part, part: { type: "reasoning", id: "p", text: "摘要", summary: "true" } },
    { ...part, part: { type: "reasoning", id: "p", text: "摘要", signature: "private" } },
  ])("拒绝未知、混用和非法字段 %j", async (event) => {
    fetchMock.mockResolvedValueOnce(
      stream(JSON.stringify({ taskId: "r01", seq: 1, ...event }) + "\n"),
    );
    await expect(read()).rejects.toThrow("Invalid agent event");
  });

  it("按 UTF-8 字节限制每个思考块与工具输入输出，不在错误中带入详情", async () => {
    const text = "中".repeat(5500);
    for (const value of [
      { ...tool, input: text },
      { ...tool, output: text },
      { id: "r", type: "reasoning", text },
    ]) {
      fetchMock.mockResolvedValueOnce(
        stream(JSON.stringify({ ...part, taskId: "r01", seq: 1, part: value }) + "\n"),
      );
      await expect(read()).rejects.toThrow(/^Invalid agent event$/);
    }
  });
});

describe("agent transport", () => {
  it("解出机器、任务与空的最新任务，按目标查询并显式携带第 0 页", async () => {
    const machine = {
      machineId: "mac01",
      name: "Mac",
      os: "darwin",
      arch: "arm64",
      version: "1.0.0",
      online: true,
      lastSeenAt: time,
      harnesses: [],
      activeTasks: [task],
    };
    const page = { catalogId: "a+b", part: 0, parts: 1, workspaces: [], sessions: [] };
    fetchMock
      .mockResolvedValueOnce(Response.json({ machines: [machine] }))
      .mockResolvedValueOnce(Response.json(page))
      .mockResolvedValueOnce(Response.json({ task }))
      .mockResolvedValueOnce(Response.json({ task: null }));
    await expect(api.listAgentMachines(signal)).resolves.toEqual([machine]);
    await expect(
      api.getAgentCatalog({ ...target, catalogId: "a+b", part: 0 }, signal),
    ).resolves.toEqual(page);
    await expect(api.getAgentTask("r01", signal)).resolves.toEqual(task);
    await expect(api.getLatestAgentTask(target, signal)).resolves.toBeNull();
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/web/v1/agent/machine/list",
      "/api/web/v1/agent/catalog?machineId=mac01&harness=codex&catalogId=a%2Bb&part=0",
      "/api/web/v1/agent/task?id=r01",
      "/api/web/v1/agent/task/latest?machineId=mac01&harness=codex&workspaceId=w01&sessionId=" +
        target.sessionId,
    ]);
    for (const [, init] of fetchMock.mock.calls) {
      expect(init?.signal).toBe(signal);
      expect(new Headers(init?.headers).get("Authorization")).toBe("Bearer old");
    }
  });

  it.each([
    { action: "create", text: "  问题\n", title: "标题" },
    { action: "send", sessionId: target.sessionId, text: "  问题\n" },
    { action: "history", sessionId: target.sessionId, before: "cursor" },
    { action: "rename", sessionId: target.sessionId, title: "标题" },
    { action: "archive", sessionId: target.sessionId },
  ] as const)("只提交 $action 白名单内的字段", async (sample) => {
    const { action, ...fields } = sample;
    const input = {
      ...target,
      taskId: "r01",
      text: "  问题\n",
      title: "标题",
      before: "cursor",
      ...sample,
      userId: 5,
      path: "/private",
      shell: "forbidden",
    };
    const accepted = { ...task, action };
    fetchMock.mockResolvedValueOnce(Response.json({ task: accepted }));
    await expect(api.submitAgentTask(input, signal)).resolves.toEqual(accepted);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/api/web/v1/agent/task");
    expect(init?.method).toBe("POST");
    expect(init?.signal).toBe(signal);
    expect(JSON.parse(String(init?.body))).toEqual({
      machineId: "mac01",
      harness: "codex",
      workspaceId: "w01",
      taskId: "r01",
      action,
      ...fields,
    });
  });

  it("普通任务与提交回执不能把空值或其他任务当作成功", async () => {
    fetchMock
      .mockResolvedValueOnce(Response.json({ task: null }))
      .mockResolvedValueOnce(Response.json({ task: { ...task, taskId: "r02" } }))
      .mockResolvedValueOnce(Response.json({}));
    await expect(api.getAgentTask("r01", signal)).rejects.toThrow();
    await expect(
      api.submitAgentTask({ ...target, taskId: "r01", action: "archive" }, signal),
    ).rejects.toThrow();
    await expect(api.getLatestAgentTask(target, signal)).rejects.toThrow();
  });

  it("最新生成须有任务 ID 并匹配完整目标，不能用管理任务替代", async () => {
    for (const fields of [{ taskId: "" }, { workspaceId: "other" }, { action: "rename" }]) {
      fetchMock.mockResolvedValueOnce(Response.json({ task: { ...task, ...fields } }));
      await expect(api.getLatestAgentTask(target, signal)).rejects.toThrow();
    }
    fetchMock.mockResolvedValueOnce(Response.json({ task }));
    await expect(api.getLatestAgentTask(target, signal)).resolves.toEqual(task);
  });

  it.each([{ code: 10009 }, { code: 10009, message: "冲突" }])(
    "HTTP 200 的业务错误对普通读取和流握手均保留错误码 %j",
    async (error) => {
      fetchMock.mockImplementation(async () => Response.json({ error }));
      const expected = { status: 200, structured: { code: 10009 } };
      await expect(
        api.getAgentCatalog({ ...target, catalogId: "c01", part: 0 }, signal),
      ).rejects.toMatchObject(expected);
      await expect(read()).rejects.toMatchObject(expected);
      await expect(api.listHarnessRules()).rejects.toMatchObject(expected);
    },
  );

  it("逐字节拆开中文并保留跨块半行，忽略空行，处理同一块内的多条事件", async () => {
    const next = { ...delta, seq: 4, text: "继续" };
    const end = { taskId: "r01", seq: 5, type: "done", sessionId: target.sessionId };
    const body = new ReadableStream({
      start(controller) {
        for (const b of encoder.encode(JSON.stringify(delta))) controller.enqueue(Uint8Array.of(b));
        controller.enqueue(
          encoder.encode("\n \r\n\n" + JSON.stringify(next) + "\n" + JSON.stringify(end) + "\n"),
        );
        controller.close();
      },
    });
    fetchMock.mockResolvedValueOnce(stream(body));
    await expect(read(2)).resolves.toEqual([delta, next, end]);
    expect(body.locked).toBe(false);
  });

  it("单行上限按 UTF-8 字节计算，接受 256 KiB，超一字节拒绝", async () => {
    const line = JSON.stringify(delta);
    const padded = line + " ".repeat(256 * 1024 - encoder.encode(line).length);
    fetchMock
      .mockResolvedValueOnce(stream(padded + "\n"))
      .mockResolvedValueOnce(stream(padded + " \n"));
    await expect(read(2)).resolves.toEqual([delta]);
    await expect(read(2)).rejects.toThrow();
  });

  it("保留历史末页空游标、合法空格增量、绑定、用户、工具与任务失败", async () => {
    const events = [
      { type: "history", messages: [], before: null },
      { type: "user", messageId: "u1", text: "问题", createdAt: time },
      { type: "bound", sessionId: target.sessionId },
      { type: "delta", messageId: "a1", text: " " },
      { type: "tool", toolId: "t1", name: "read", phase: "started" },
      { type: "error", reason: "interrupted" },
    ].map((event, index) => ({ taskId: "r01", seq: index + 1, ...event }));
    fetchMock.mockResolvedValueOnce(stream(events.map((e) => JSON.stringify(e) + "\n").join("")));
    await expect(read()).resolves.toEqual(events);
  });

  it("旧历史按原生数组顺序读取，不能因设备时间回跳拒绝整页", async () => {
    const event = {
      taskId: "r01",
      seq: 1,
      type: "history",
      before: null,
      messages: [
        { role: "user", messageId: "one", text: "先问", createdAt: time },
        { role: "assistant", messageId: "two", text: "再答", createdAt: "2026-12-23T14:59:59Z" },
      ],
    };
    fetchMock.mockResolvedValueOnce(stream(JSON.stringify(event) + "\n"));
    await expect(read()).resolves.toEqual([event]);
  });

  it("最后一行缺 LF 即使是完整 JSON 也不应用，已收齐的事件仍可用于续传", async () => {
    const response = stream(JSON.stringify(delta) + "\n" + JSON.stringify({ ...delta, seq: 4 }));
    fetchMock.mockResolvedValueOnce(response);
    const events: AgentEvent[] = [];
    await expect(read(2, events)).rejects.toThrow();
    expect(events).toEqual([delta]);
    expect(response.body?.locked).toBe(false);
  });

  it.each([
    { type: "unknown" },
    { taskId: "r02" },
    { seq: 0 },
    { seq: 1.5 },
    { seq: 2 ** 53 },
    { messageId: "" },
    { text: null },
    { type: "done", sessionId: "" },
    { type: "done", sessionId: "a".repeat(63) },
    { type: "done", sessionId: "g".repeat(64) },
    { type: "bound", sessionId: "A".repeat(64) },
    { type: "bound", sessionId: "a".repeat(65) },
    { type: "user", createdAt: null },
    { type: "history", messages: [], before: "" },
    { type: "history", messages: [], before: "dir/session" },
    { type: "history", messages: [], before: "dir\\session" },
    { type: "history", messages: [], before: "dir:session" },
    { type: "history", messages: [{ role: "system" }], before: null },
    { type: "tool", toolId: "t1", name: "read", phase: "unknown" },
    { type: "error", reason: "stderr" },
  ])("非法事件立即停止并释放读取器 %j", async (fields) => {
    const { body, cancel } = openStream(
      encoder.encode(JSON.stringify({ ...delta, ...fields }) + "\n"),
    );
    const events = api.streamAgentTask("r01", 2, signal)[Symbol.asyncIterator]();
    await expect(events.next()).rejects.toThrow();
    expect(cancel).toHaveBeenCalledOnce();
    expect(body.locked).toBe(false);
  });

  it.each([
    ["非法 JSON", encoder.encode("{\n")],
    ["非法 UTF-8", Uint8Array.of(0xff, 10)],
    ["超过 256 KiB 的未结束行", encoder.encode("中".repeat(90_000))],
  ] as const)("拒绝%s", async (_, bytes) => {
    const { body, cancel } = openStream(bytes);
    await expect(read()).rejects.toThrow();
    expect(cancel).toHaveBeenCalledOnce();
    expect(body.locked).toBe(false);
  });

  it("读取握手只刷新一次，重试继续用同一个 after 并交付首条事件", async () => {
    const event = { ...delta, seq: 4 };
    fetchMock
      .mockResolvedValueOnce(Response.json({ error: { code: 10001, message: "过期" } }))
      .mockResolvedValueOnce(Response.json({ accessToken: "new" }))
      .mockResolvedValueOnce(stream(JSON.stringify(event) + "\n"));
    await expect(read(3)).resolves.toEqual([event]);
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/web/v1/agent/task/stream?id=r01&after=3",
      "/api/web/v1/token/refresh",
      "/api/web/v1/agent/task/stream?id=r01&after=3",
    ]);
    const init = fetchMock.mock.calls[2][1];
    expect(init?.signal).toBe(signal);
    expect(new Headers(init?.headers).get("Authorization")).toBe("Bearer new");
    expect(new Headers(init?.headers).get("Accept")).toBe("application/x-ndjson");
  });

  it("写入遇到过期令牌只续期，不自动重发 POST", async () => {
    fetchMock
      .mockResolvedValueOnce(new Response(null, { status: 401 }))
      .mockResolvedValueOnce(Response.json({ accessToken: "new" }));
    await expect(
      api.submitAgentTask({ ...target, taskId: "r01", action: "send", text: "问题" }, signal),
    ).rejects.toMatchObject({
      structured: { messageKey: "error.retry_after_refresh" },
    });
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "/api/web/v1/agent/task",
      "/api/web/v1/token/refresh",
    ]);
  });

  it("调试台上游只有数字码而缺少消息时仍不触发本地登录刷新", async () => {
    fetchMock
      .mockResolvedValueOnce(Response.json({ error: { code: 10001 } }))
      .mockResolvedValueOnce(Response.json({ accessToken: "new" }));
    await expect(api.playgroundChatStream(1, {}, vi.fn())).rejects.toMatchObject({ status: 200 });
    expect(fetchMock).toHaveBeenCalledOnce();
  });

  it("终态后从末尾读到空流时不合成成功事件", async () => {
    fetchMock.mockResolvedValueOnce(stream("\n"));
    await expect(read()).resolves.toEqual([]);
    expect(fetchMock.mock.calls[0][0]).toBe("/api/web/v1/agent/task/stream?id=r01&after=0");
  });

  it("切换账号撤销后不再交付同一块的后续事件，不弹提示", async () => {
    const onError = vi.spyOn(toast, "error");
    const controller = new AbortController();
    const response = stream(
      JSON.stringify(delta) + "\n" + JSON.stringify({ ...delta, seq: 4 }) + "\n",
    );
    fetchMock.mockResolvedValueOnce(response);
    const events = api.streamAgentTask("r01", 2, controller.signal)[Symbol.asyncIterator]();
    await expect(events.next()).resolves.toMatchObject({ value: delta });
    controller.abort();
    await expect(events.next()).rejects.toMatchObject({ name: "AbortError" });
    expect(response.body?.locked).toBe(false);
    expect(onError).not.toHaveBeenCalled();
  });

  it("读取等待中撤销会立即关闭本页读者", async () => {
    const controller = new AbortController();
    const { body, cancel } = openStream(encoder.encode(JSON.stringify(delta) + "\n"));
    const events = api.streamAgentTask("r01", 2, controller.signal)[Symbol.asyncIterator]();
    await events.next();
    const waiting = events.next();
    controller.abort();
    await expect(waiting).rejects.toMatchObject({ name: "AbortError" });
    expect(cancel).toHaveBeenCalledOnce();
    expect(body.locked).toBe(false);
  });

  it("消费方在序号缺口处退出时释放待续传的读取器", async () => {
    const { body, cancel } = openStream(encoder.encode(JSON.stringify(delta) + "\n"));
    for await (const event of api.streamAgentTask("r01", 1, signal)) {
      expect(event.seq).toBe(3);
      break;
    }
    expect(cancel).toHaveBeenCalledOnce();
    expect(body.locked).toBe(false);
  });
});
