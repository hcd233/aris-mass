import { afterEach, describe, expect, it, vi } from "vitest";
import { sessionApi } from "./session";

function reply(body: object) {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(body)));
}
afterEach(() => vi.unstubAllGlobals());

describe("deleteSession", () => {
  it("returns a confirmed single deletion", async () => {
    reply({ error: null, deletedCount: 1 });
    await expect(sessionApi.deleteSession(7)).resolves.toMatchObject({ deletedCount: 1 });
  });

  it.each([0, undefined])(
    "rejects an unconfirmed deletion (deletedCount: %s)",
    async (deletedCount) => {
      reply({ error: null, deletedCount });
      await expect(sessionApi.deleteSession(7)).rejects.toThrow();
    },
  );

  it.each([undefined, 1])(
    "reports the server's item failure (deletedCount: %s)",
    async (deletedCount) => {
      reply({ error: null, deletedCount, failures: [{ id: 7, error: "no permission" }] });
      await expect(sessionApi.deleteSession(7)).rejects.toThrow("no permission");
    },
  );
});
