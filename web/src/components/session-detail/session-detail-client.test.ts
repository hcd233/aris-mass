import { afterEach, describe, expect, it, vi } from "vitest";
import { loadSessionMetadata } from "./session-metadata-load";

const metadata = {
  id: 7,
  apiKeyName: "example",
  createdAt: "",
  updatedAt: "",
  messageCount: 0,
  toolCount: 0,
};

function response(code: number, status = 200) {
  return Response.json({ error: { code, message: "internal details" } }, { status });
}

afterEach(() => vi.unstubAllGlobals());

describe("会话详情元数据", () => {
  it.each([
    [10003, true, "not-found"],
    [10003, false, "unavailable"],
    [10002, true, "unavailable"],
    [10002, false, "unavailable"],
    [10000, false, "failed"],
  ] as const)("业务码 %s、管理员 %s：%s", async (code, isAdmin, status) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response(code)));
    expect(await loadSessionMetadata(7, isAdmin)).toMatchObject({ status });
  });

  it.each([
    [403, "unavailable"],
    [502, "failed"],
  ] as const)("非 JSON 的 HTTP %s：%s", async (httpStatus, status) => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response("proxy", { status: httpStatus })),
    );
    expect(await loadSessionMetadata(7, true)).toMatchObject({ status });
  });

  it("空成功载荷不能证明会话不存在", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({})));
    expect(await loadSessionMetadata(7, true)).toMatchObject({ status: "failed" });
  });

  it("暂时断网后重试同一会话，恢复真实详情", async () => {
    const fetch = vi
      .fn()
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValueOnce(Response.json({ session: metadata }));
    vi.stubGlobal("fetch", fetch);
    expect(await loadSessionMetadata(7, false)).toEqual({
      status: "failed",
      messageKey: "error.network_failed",
    });
    expect(await loadSessionMetadata(7, false)).toEqual({ status: "ready", session: metadata });
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      "/api/web/v1/session/metadata?id=7",
      "/api/web/v1/session/metadata?id=7",
    ]);
  });
});
