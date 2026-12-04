import { describe, expect, it, vi } from "vitest";
import { upstreamApi } from "@/lib/api/upstream";
import { request } from "@/lib/api/core";
import { buildModelListParams } from "../model-list-params";

vi.mock("@/lib/api/core", () => ({ API_PREFIX: "/api/web/v1", request: vi.fn() }));

describe("view isolation", () => {
  it("keeps flat-only dimensions and sorting out of the grouped request", async () => {
    const signal = new AbortController().signal;
    await upstreamApi.listUpstream(1, 10, "gpt", "alice", undefined, signal);
    expect(request).toHaveBeenLastCalledWith(
      "/api/web/v1/upstream/list?page=1&pageSize=10&query=gpt&username=alice",
      { signal },
    );
  });

  it("flat params carry only the dimensions that are actually set", () => {
    const flat = buildModelListParams({
      page: 1,
      pageSize: 10,
      freeText: "",
      params: { status: "disabled" },
      sortField: "alias",
      sort: "asc",
    });
    expect(flat.status).toBe("disabled");
    expect(flat.capability).toBeUndefined();
    expect(flat.endpointID).toBeUndefined();
  });
});
