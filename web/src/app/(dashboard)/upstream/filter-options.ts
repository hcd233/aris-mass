import { upstreamApi } from "@/lib/api/upstream";
import { userApi } from "@/lib/api/user";
import type { PageInfo } from "@/lib/types";
import type { FacetDef } from "@/components/filter-bar/types";
import { MODEL_CAPABILITIES } from "./model-list-params";

const PAGE_SIZE = 20;
function optionPage({
  items,
  pageInfo,
}: {
  items?: { id: number; name: string }[];
  pageInfo?: PageInfo;
}) {
  return {
    items: (items ?? []).map(({ id, name }) => ({
      value: String(id),
      label: name + " (#" + id + ")",
    })),
    hasMore: !!pageInfo && pageInfo.page * pageInfo.pageSize < pageInfo.total,
  };
}

export async function loadOwnerOptions(query: string, page: number) {
  return optionPage(await userApi.listUsers(page, PAGE_SIZE, { query }));
}
export async function loadEndpointOptions(query: string, page: number) {
  return optionPage(await upstreamApi.listEndpointOptions(query, page, PAGE_SIZE));
}

export function buildFlatFacets(t: (key: string) => string, owners: FacetDef[]): FacetDef[] {
  return [
    {
      key: "missingOnly",
      label: t("upstream.filter_config_missing"),
      options: ["true"],
      formatValue: () => t("upstream.filter_config_missing_value"),
      target: "param",
      single: true,
    },
    {
      key: "status",
      label: t("upstream.filter_status"),
      options: ["enabled", "disabled"],
      formatValue: (v) =>
        v === "enabled" ? t("upstream.status_enabled") : t("upstream.status_disabled"),
      target: "param",
      single: true,
    },
    {
      key: "capability",
      label: t("upstream.filter_capability"),
      options: MODEL_CAPABILITIES,
      formatValue: (v) => t("models.capability_" + v),
      target: "param",
      single: true,
    },
    {
      key: "endpointID",
      label: t("upstream.filter_endpoint"),
      searchOptions: loadEndpointOptions,
      target: "param",
      single: true,
    },
    ...owners,
  ];
}
