import { afterEach, expect, it, vi } from "vitest";
import { parseError } from "../api-errors";
import { ApiError, fetchWithAuth, publicGet, resolveResponse } from "./core";

const a = "11111111-1111-4111-8111-111111111111";
const b = "22222222-2222-4222-9222-222222222222";
it.each([10000, 10234, "bad_gateway"])("错误详情只使用安全的本地化提示（%s）", (code) => {
  const body = JSON.stringify({ error: { code, message: "private-text", traceId: b } });
  const error = parseError(new ApiError(503, body, a));
  expect(error.traceId).toBe(a);
  expect(error.message).not.toContain("private-text");
  expect(error.messageKey).toBeTruthy();
});

const failure = (id?: string) =>
  Response.json(
    { error: { code: 10002, message: "denied", traceId: b }, traceId: b },
    { headers: id ? { "X-Trace-Id": id } : {} },
  );

afterEach(() => vi.unstubAllGlobals());

it("请求编号只来自单值响应头", async () => {
  for (const id of [
    undefined,
    `${a}, ${b}`,
    a.replace("4111", "5111"),
    a.replace("8111", "7111"),
    a.replace("1111", "ABCD"),
    `urn:uuid:${a}`,
    a,
  ]) {
    const err = await resolveResponse(failure(id)).catch(parseError);
    expect(err).toMatchObject({ code: 10002 });
    expect((err as ReturnType<typeof parseError>).traceId).toBe(id === a ? a : undefined);
  }
});

it("公开请求反序结束也保留各自编号，纯文本错误不回显正文", async () => {
  const first = Promise.withResolvers<Response>();
  vi.stubGlobal(
    "fetch",
    vi.fn().mockReturnValueOnce(first.promise).mockResolvedValueOnce(failure(b)),
  );
  const pending = publicGet("/a").catch(parseError);
  await expect(publicGet("/b")).rejects.toMatchObject({ traceId: b });
  first.resolve(new Response("private-body", { status: 503, headers: { "x-trace-id": a } }));
  await expect(pending).resolves.toMatchObject({
    traceId: a,
    httpStatus: 503,
    messageKey: "error.http_503",
  });
});

it("未知 HTTP 错误与响应读取失败只显示安全说明和本次编号", async () => {
  const stream = new ReadableStream({
    start(c) {
      c.error(new Error("private-read"));
    },
  });
  for (const body of ["private-html", stream]) {
    const response = new Response(body, { status: 418, headers: { "X-Trace-Id": a } });
    const err = await resolveResponse(response).catch(parseError);
    expect(err).toMatchObject({ traceId: a, messageKey: "error.unknown" });
  }
});

it("流式握手拒绝不需要成功读取流就有编号", async () => {
  await expect(fetchWithAuth(async () => failure(a), "text/event-stream")).rejects.toMatchObject({
    traceId: a,
  });
});
