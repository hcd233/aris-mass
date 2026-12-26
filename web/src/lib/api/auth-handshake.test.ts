import { toast } from "sonner";
import { showErrorToast } from "../api-error-handler";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearTokens, getAccessToken, getRefreshToken, saveTokens } from "../token-store";
import { AUTH_EXPIRED_EVENT, request, refreshSession } from "./core";
import { authApi } from "./auth";
import { datasetApi } from "./dataset";
import { playgroundApi } from "./playground";

const fetchMock = vi.fn<typeof fetch>();
const expired = vi.fn();
const rejected = (status = 200, code = 10001) =>
  Response.json({ error: { code, message: "denied" } }, { status });
const rotated = () => Response.json({ accessToken: "new-access", refreshToken: "new-refresh" });
const chat = (onLine = vi.fn()) =>
  playgroundApi.playgroundChatStream(7, { model: "example" }, onLine);
const authHeaders = () =>
  fetchMock.mock.calls.map(([, init]) => new Headers(init?.headers).get("Authorization"));

beforeEach(() => {
  const data = new Map<string, string>([["locale", "en"]]);
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => data.set(k, v),
    removeItem: (k: string) => data.delete(k),
  });
  vi.stubGlobal("window", new EventTarget());
  window.addEventListener(AUTH_EXPIRED_EVENT, expired.mockReset());
  vi.stubGlobal("fetch", fetchMock.mockReset());
  saveTokens({ accessToken: "old-access", refreshToken: "old-refresh" });
});
afterEach(() => vi.unstubAllGlobals());

it.each([false, true])(
  "取消后立即重新授权，迟到响应不能覆写本轮 Cookie（跨标签：%s）",
  async (crossTab) => {
    let nextTab = authApi;
    if (crossTab) {
      // 两份独立模块没有共享的 Promise 队列，浏览器只按锁名串行。
      vi.resetModules();
      nextTab = (await import("./auth")).authApi;
      const locks = new Map<string, Promise<unknown>>();
      vi.stubGlobal("navigator", {
        locks: {
          request(name: string, run: () => Promise<unknown>) {
            const task = (locks.get(name) ?? Promise.resolve()).then(run);
            locks.set(name, task);
            return task;
          },
        },
      });
    }
    const first = Promise.withResolvers<Response>();
    let cookie = "";
    fetchMock
      .mockImplementationOnce(async () => {
        const reply = await first.promise;
        cookie = "github";
        return reply;
      })
      .mockImplementationOnce(async () => {
        cookie = "google";
        return Response.json({ redirectURL: "https://example.com/?state=google" });
      });
    const cancelled = authApi.oauth2Login("github");
    const current = nextTab.oauth2Login("google");
    await Promise.resolve();
    first.resolve(Response.json({ redirectURL: "https://example.com/?state=github" }));
    await cancelled;
    const result = await current;
    expect(new URL(result.redirectURL!).searchParams.get("state")).toBe(cookie);
    expect(cookie).toBe("google");
  },
);

it("前一轮授权失败不阻塞下一轮发起", async () => {
  fetchMock
    .mockRejectedValueOnce(new TypeError("offline"))
    .mockResolvedValueOnce(Response.json({ redirectURL: "https://example.com/?state=next" }));
  const first = authApi.oauth2Login("github");
  const second = authApi.oauth2Login("google");
  await expect(first).rejects.toThrow("offline");
  await expect(second).resolves.toHaveProperty("redirectURL", "https://example.com/?state=next");
});

it("Playground 读取中断归属已握手的请求，停止操作仍为取消", async () => {
  const id = "11111111-1111-4111-8111-111111111111";
  for (const error of [new Error("private-read"), new DOMException("stop", "AbortError")]) {
    const body = new ReadableStream({
      start(c) {
        c.error(error);
      },
    });
    fetchMock.mockResolvedValueOnce(
      new Response(body, { headers: { "Content-Type": "text/event-stream", "X-Trace-Id": id } }),
    );
    if (error.name === "AbortError") await expect(chat()).rejects.toBe(error);
    else await expect(chat()).rejects.toMatchObject({ traceId: id });
  }
});

it("换号后迟到的业务拒绝不在新会话弹出", async () => {
  const later = Promise.withResolvers<Response>();
  const notify = vi.spyOn(toast, "error");
  try {
    fetchMock.mockReturnValueOnce(later.promise);
    const first = request("/cron/trigger", { method: "POST" }).catch((err) =>
      showErrorToast(err, { description: "running" }),
    );
    saveTokens({ accessToken: "different-user", refreshToken: "different-refresh" });
    const old = rejected(200, 10009);
    old.headers.set("X-Trace-Id", "11111111-1111-4111-8111-111111111111");
    later.resolve(old);
    await first;
    expect(notify).not.toHaveBeenCalled();
  } finally {
    notify.mockRestore();
  }
});

it.each(['data: {"error":{"message":"private-text"}}\n\n', "data: {}\n\n"])(
  "缺少成功尾帧时不能把正常 EOF 当成成功 %#",
  async (body) => {
    const traceId = "11111111-1111-4111-8111-111111111111";
    fetchMock.mockResolvedValueOnce(
      new Response(body, {
        headers: { "Content-Type": "text/event-stream", "X-Trace-Id": traceId },
      }),
    );
    await expect(chat()).rejects.toMatchObject({ traceId });
    expect(fetchMock).toHaveBeenCalledOnce();
  },
);

describe("stream handshake", () => {
  it("只为确实已提示登录过期的失败设置通知标记", async () => {
    fetchMock.mockResolvedValueOnce(rejected()).mockResolvedValueOnce(rejected());
    await expect(request("/resource", { method: "PATCH" })).rejects.toMatchObject({
      status: 401,
      notified: true,
    });
    expect(expired).toHaveBeenCalledOnce();
  });

  it("does not replay an ambiguous empty upstream 401", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 401 }));
    await expect(chat()).rejects.toMatchObject({ status: 401 });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(getRefreshToken()).toBe("old-refresh");
  });
  it("clears stale in-memory identity even when another tab has cleared storage", async () => {
    clearTokens();
    fetchMock.mockResolvedValueOnce(rejected());
    await expect(request("/resource")).rejects.toMatchObject({ status: 401 });
    expect(expired).toHaveBeenCalledTimes(1);
  });
  it.each(["POST", "PATCH", "DELETE"])(
    "refreshes credentials without automatically repeating a %s mutation",
    async (method) => {
      fetchMock.mockResolvedValueOnce(rejected()).mockResolvedValueOnce(rotated());
      await expect(request("/resource", { method })).rejects.toMatchObject({
        structured: { messageKey: "error.retry_after_refresh" },
      });
      expect(fetchMock.mock.calls.map(([url]) => String(url))).toEqual([
        "/resource",
        "/api/web/v1/token/refresh",
      ]);
      expect(getAccessToken()).toBe("new-access");
    },
  );
  it.each([200, 401])(
    "refreshes on local %s/10001 but delivers SSE only after an explicit retry",
    async (status) => {
      const onLine = vi.fn();
      fetchMock
        .mockResolvedValueOnce(rejected(status))
        .mockResolvedValueOnce(rotated())
        .mockResolvedValueOnce(
          new Response("data: hello\n\ndata: [DONE]\n\n", {
            headers: { "Content-Type": "text/event-stream; charset=utf-8" },
          }),
        );
      await expect(chat(onLine)).rejects.toMatchObject({
        structured: { messageKey: "error.retry_after_refresh" },
      });
      expect(authHeaders()).toEqual(["Bearer old-access", null]);
      expect(onLine).not.toHaveBeenCalled();
      await chat(onLine);
      expect(authHeaders()).toEqual(["Bearer old-access", null, "Bearer new-access"]);
      expect(onLine.mock.calls).toEqual([["data: hello"], ["data: [DONE]"]]);
    },
  );

  it.each([() => rejected(), () => new Response(null, { status: 401 })])(
    "refreshes before handing the untouched NDJSON body to the caller",
    async (denied) => {
      const stream = new Response(new ReadableStream(), {
        headers: { "Content-Type": "application/x-ndjson", "X-Total-Sessions": "3" },
      });
      const clone = vi.spyOn(stream, "clone");
      fetchMock
        .mockResolvedValueOnce(denied())
        .mockResolvedValueOnce(rotated())
        .mockResolvedValueOnce(stream);
      const result = await datasetApi.exportDatasetStream({});
      expect(result.body).toBe(stream.body);
      expect(result.body.locked).toBe(false);
      expect(stream.bodyUsed).toBe(false);
      expect(clone).not.toHaveBeenCalled();
      expect(result.total).toBe(3);
    },
  );

  it.each([() => rejected(), () => new Response(null, { status: 401 })])(
    "expires the session on a second dataset handshake rejection, without a third attempt",
    async (second) => {
      fetchMock
        .mockResolvedValueOnce(new Response(null, { status: 401 }))
        .mockResolvedValueOnce(rotated())
        .mockResolvedValueOnce(second());
      await expect(datasetApi.exportDatasetStream({})).rejects.toMatchObject({ status: 401 });
      expect(getRefreshToken()).toBeNull();
      expect(expired).toHaveBeenCalledTimes(1);
      expect(fetchMock).toHaveBeenCalledTimes(3);
    },
  );

  it.each([
    [
      401,
      {
        error: {
          type: "authentication_error",
          code: "invalid_api_key",
          message: "provider rejected key",
        },
      },
    ],
    [200, { error: { code: 10002, message: "forbidden" } }],
    [503, { error: { code: 10001, message: "gateway unavailable" } }],
    [200, { choices: [] }],
  ])("does not replay POST or hide a non-session handshake failure (%s)", async (status, body) => {
    fetchMock.mockResolvedValueOnce(Response.json(body, { status }));
    await expect(chat()).rejects.toMatchObject({ status });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(getAccessToken()).toBe("old-access");
  });

  it("never retries a POST after SSE delivery starts", async () => {
    let streamController!: ReadableStreamDefaultController<Uint8Array>;
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        streamController = controller;
        controller.enqueue(new TextEncoder().encode("data: hello\n\n"));
      },
    });
    fetchMock.mockResolvedValueOnce(
      new Response(stream, { headers: { "Content-Type": "text/event-stream" } }),
    );
    const onLine = vi.fn(() => streamController.error(new Error("stream interrupted")));
    await expect(chat(onLine)).rejects.toThrow("stream interrupted");
    expect(onLine).toHaveBeenCalledWith("data: hello");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe("请求编号与凭据续期", () => {
  const a = "11111111-1111-4111-8111-111111111111";
  const b = "22222222-2222-4222-9222-222222222222";
  const c = "33333333-3333-4333-a333-333333333333";
  const tagged = (res: Response, id: string) => {
    res.headers.set("X-Trace-Id", id);
    return res;
  };

  it("共享一次成功续期，重放失败取新编号，不重放的写请求保留原拒绝编号", async () => {
    fetchMock
      .mockResolvedValueOnce(tagged(rejected(), a))
      .mockResolvedValueOnce(tagged(rejected(), a))
      .mockResolvedValueOnce(tagged(rotated(), b))
      .mockResolvedValueOnce(tagged(rejected(200, 10002), c));
    await Promise.all([
      expect(request("/get")).rejects.toMatchObject({ traceId: c, structured: { traceId: c } }),
      expect(request("/post", { method: "POST" })).rejects.toMatchObject({
        traceId: a,
        structured: { traceId: a },
      }),
    ]);
    expect(fetchMock).toHaveBeenCalledTimes(4);
  });

  it("续期被拒取续期编号，续期网络失败不回退到首次请求", async () => {
    fetchMock
      .mockResolvedValueOnce(tagged(rejected(), a))
      .mockRejectedValueOnce(new TypeError("offline"));
    await expect(request("/get")).rejects.not.toHaveProperty("traceId");
    fetchMock
      .mockResolvedValueOnce(tagged(rejected(), a))
      .mockResolvedValueOnce(tagged(rejected(), b));
    await expect(request("/get")).rejects.toMatchObject({ traceId: b, notified: true });
  });

  it("重试成功不把错误元数据混进正常结果", async () => {
    fetchMock
      .mockResolvedValueOnce(tagged(rejected(), a))
      .mockResolvedValueOnce(tagged(rotated(), b))
      .mockResolvedValueOnce(tagged(Response.json({ value: 1 }), c));
    await expect(request("/get")).resolves.toEqual({ value: 1 });
    expect(expired).not.toHaveBeenCalled();
  });
});

describe("session refresh", () => {
  it.each([rotated, rejected])("新账号独立续期，旧回执不能覆盖或清空新凭据 %#", async (reply) => {
    const pending = Promise.withResolvers<Response>();
    fetchMock
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce(Response.json({ accessToken: "second-rotated" }));
    const old = refreshSession();
    saveTokens({ accessToken: "second", refreshToken: "next-refresh" });
    const next = refreshSession();
    pending.resolve(reply());
    await expect(old).rejects.toThrow();
    await expect(next).resolves.toBeUndefined();
    expect(getAccessToken()).toBe("second-rotated");
    expect(getRefreshToken()).toBe("next-refresh");
    expect(expired).not.toHaveBeenCalled();
  });

  it.each([
    ["503", () => Promise.resolve(rejected(503))],
    ["network error", () => Promise.reject(new TypeError("Failed to fetch"))],
    ["invalid JSON", () => Promise.resolve(new Response("{"))],
    ["missing token", () => Promise.resolve(Response.json({}))],
    [
      "wrong token type",
      () => Promise.resolve(Response.json({ accessToken: "unexpected", refreshToken: 3 })),
    ],
    ["other business error", () => Promise.resolve(rejected(200, 10000))],
  ] as const)(
    "keeps both credentials on refresh %s, and permits later recovery",
    async (_, response) => {
      fetchMock.mockResolvedValueOnce(rejected()).mockImplementationOnce(response);
      await expect(request("/resource")).rejects.toThrow();
      expect(getRefreshToken()).toBe("old-refresh");
      expect(getAccessToken()).toBe("old-access");
      expect(expired).not.toHaveBeenCalled();
      fetchMock
        .mockResolvedValueOnce(rejected())
        .mockResolvedValueOnce(rotated())
        .mockResolvedValueOnce(Response.json({ ok: true }));
      await expect(request("/resource")).resolves.toEqual({ ok: true });
    },
  );

  it.each([
    () => rejected(),
    () => new Response(null, { status: 401 }),
    () => rejected(200, 10003),
  ])(
    "clears credentials for a rejected refresh or a deleted session owner without replay",
    async (response) => {
      fetchMock.mockResolvedValueOnce(rejected()).mockResolvedValueOnce(response());
      await expect(request("/resource")).rejects.toMatchObject({ status: 401 });
      expect(getAccessToken()).toBeNull();
      expect(getRefreshToken()).toBeNull();
      expect(expired).toHaveBeenCalledTimes(1);
      expect(fetchMock).toHaveBeenCalledTimes(2);
    },
  );

  it("shares a refresh between a JSON request and a delayed stream handshake", async () => {
    let finish!: (response: Response) => void;
    fetchMock.mockImplementation(async (url, init) => {
      if (String(url).endsWith("/token/refresh")) return rotated();
      const isExport = String(url).includes("/dataset/export");
      if (new Headers(init?.headers).get("Authorization") === "Bearer old-access") {
        return isExport
          ? new Promise<Response>((resolve) => {
              finish = resolve;
            })
          : rejected();
      }
      return isExport
        ? new Response("{}\n", { headers: { "Content-Type": "application/x-ndjson" } })
        : Response.json({ ok: true });
    });
    const exportRequest = datasetApi.exportDatasetStream({});
    await expect(request("/resource")).resolves.toEqual({ ok: true });
    finish(rejected());
    await expect(exportRequest).resolves.toHaveProperty("body");
    expect(
      fetchMock.mock.calls.filter(([url]) => String(url).endsWith("/token/refresh")),
    ).toHaveLength(1);
  });

  it("restores a refresh-only session through the shared refresh even after an outage", async () => {
    clearTokens();
    saveTokens({ refreshToken: "cold-refresh" });
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 503 }));
    await expect(refreshSession()).rejects.toMatchObject({ status: 503 });
    expect(getRefreshToken()).toBe("cold-refresh");
    expect(expired).not.toHaveBeenCalled();
    fetchMock.mockResolvedValueOnce(rotated());
    await Promise.all([refreshSession(), refreshSession()]);
    expect(getAccessToken()).toBe("new-access");
    expect(getRefreshToken()).toBe("new-refresh");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toEqual({
      refreshToken: "cold-refresh",
    });
  });
});
