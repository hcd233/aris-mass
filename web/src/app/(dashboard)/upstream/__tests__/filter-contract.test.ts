import { describe, expect, it, vi } from "vitest";
import { upstreamApi } from "@/lib/api/upstream";
import { request } from "@/lib/api/core";
import { buildModelListParams } from "../model-list-params";
import { buildFlatFacets, loadEndpointOptions, loadOwnerOptions } from "../filter-options";

vi.mock("@/lib/api/core", () => ({ API_PREFIX: "/api/web/v1", request: vi.fn() }));
const url = () => new URL(vi.mocked(request).mock.lastCall![0], "https://test.invalid");
const base = { page: 1, pageSize: 20, freeText: "", sortField: "alias", sort: "asc" } as const;

describe("flat filter contract", () => {
  it.each(["text", "image", "pdf", "video", "audio"])(
    "sends the selected %s modality and missingOnly",
    async (capability) => {
      const facets = buildFlatFacets((k) => k, []);
      expect(facets.find((f) => f.key === "capability")?.options).toContain(capability);
      expect(facets.find((f) => f.key === "missingOnly")).toMatchObject({
        target: "param",
        options: ["true"],
      });
      await upstreamApi.listModelsPage(
        buildModelListParams({ ...base, params: { capability, missingOnly: "true" } }),
      );
      expect(url().searchParams.get("capability")).toBe(capability);
      expect(url().searchParams.get("missingOnly")).toBe("true");
      await upstreamApi.listModelsPage(buildModelListParams({ ...base, params: {} }));
      expect(url().searchParams.has("missingOnly")).toBe(false);
      expect(url().searchParams.has("capability")).toBe(false);
    },
  );
  it("searches endpoints outside the grouped page and distinguishes equal names", async () => {
    vi.mocked(request).mockResolvedValueOnce({
      items: [
        { id: 501, name: "same" },
        { id: 502, name: "same" },
      ],
      pageInfo: { page: 2, pageSize: 20, total: 45 },
    });
    const page = await loadEndpointOptions("same", 2);
    expect(url().pathname).toBe("/api/web/v1/upstream/endpoint-options");
    expect(Object.fromEntries(url().searchParams)).toEqual({
      query: "same",
      page: "2",
      pageSize: "20",
    });
    expect(page).toEqual({
      items: [
        { value: "501", label: "same (#501)" },
        { value: "502", label: "same (#502)" },
      ],
      hasMore: true,
    });
  });
  it("searches owner pages beyond the initial 500 and selects by ID", async () => {
    vi.mocked(request).mockResolvedValueOnce({
      error: null,
      items: [
        { id: 501, name: "owner name" },
        { id: 502, name: "owner name" },
      ],
      pageInfo: { page: 26, pageSize: 20, total: 502 },
    });
    const owners = await loadOwnerOptions("owner name", 26);
    expect(url().pathname).toBe("/api/web/v1/user/list");
    expect(Object.fromEntries(url().searchParams)).toEqual({
      page: "26",
      pageSize: "20",
      query: "owner name",
    });
    expect(owners.hasMore).toBe(false);
    expect(owners.items.map((o) => o.label)).toEqual(["owner name (#501)", "owner name (#502)"]);
    await upstreamApi.listModelsPage(
      buildModelListParams({ ...base, params: { ownerUserID: "502" } }),
    );
    expect(url().searchParams.get("ownerUserID")).toBe("502");
    await upstreamApi.listUpstream(1, 20, undefined, undefined, 502);
    expect(url().searchParams.get("ownerUserID")).toBe("502");
  });
});
