import { act } from "react";
import { expect, it, vi } from "vitest";
import { useAuditList } from "@/app/(dashboard)/audit/use-audit-list";
import { renderHook, stubLocalStorage } from "../../../test/render-hook";
import { FilterBar } from "./filter-bar";

vi.mock("@/lib/i18n", () => ({ useT: () => (key: string) => key }));
vi.mock("@/components/glass/use-moonshot-glass", () => ({ useGlassKit: () => null }));

it.each(["新请求先返回", "旧请求先返回"])(
  "审计页返回记录时保留 model: 草稿，按新范围重取候选（%s）",
  async (order) => {
    stubLocalStorage();
    const old = Promise.withResolvers<string[]>();
    const fresh = Promise.withResolvers<string[]>();
    const start = "2026-12-20T01:00:00.000Z";
    const end = "2026-12-20T02:00:00.000Z";
    const loadOptions = vi
      .fn()
      .mockResolvedValueOnce(["initial"])
      .mockReturnValueOnce(old.promise)
      .mockReturnValueOnce(fresh.promise);
    // RecordTabs 的记录区 keepMounted，换页时只收起弹层而不重挂载筛选条。
    const hook = await renderHook(() => {
      const { filterBar, timeRange } = useAuditList({
        persistKey: "audit.model",
        placeholder: "query",
        errorTitle: "error",
        facets: [{ key: "model", label: "模型" }],
        loadOptions,
        list: async () => ({ logs: [] }),
      });
      const combo = FilterBar(filterBar).props as {
        inputValue: string;
        onInputValueChange(value: string, details: { reason: string }): void;
        onOpenChange(value: boolean, details: { reason: string }): void;
        items: { value: string }[];
      };
      return { combo, timeRange, loading: filterBar.loadingKey };
    });
    const options = () => hook.current.combo.items.map((item) => item.value);
    await act(async () =>
      hook.current.combo.onInputValueChange("model:", { reason: "input-change" }),
    );
    expect(options()).toEqual(["initial"]);
    await act(async () => hook.current.combo.onOpenChange(false, { reason: "focus-out" }));
    await act(async () => hook.current.timeRange.onChange("1h", "", ""));
    await act(async () => hook.current.combo.onOpenChange(true, { reason: "input-press" }));
    expect(hook.current.combo.inputValue).toBe("model:");
    expect(options()).toEqual([]);
    await act(async () => hook.current.timeRange.onChange("custom", start, end));
    expect(loadOptions).toHaveBeenLastCalledWith({
      field: "model",
      startTime: start,
      endTime: end,
    });
    if (order === "新请求先返回") {
      await act(async () => fresh.resolve(["current"]));
      await act(async () => old.resolve(["outdated"]));
    } else {
      await act(async () => old.resolve(["outdated"]));
      expect(options()).toEqual([]);
      expect(hook.current.loading).toBe("model");
      await act(async () => fresh.resolve(["current"]));
    }
    expect(options()).toEqual(["current"]);
    expect(hook.current.loading).toBeNull();
    expect(loadOptions).toHaveBeenCalledTimes(3);
  },
);
