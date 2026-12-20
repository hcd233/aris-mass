import { act, Children, isValidElement, type ComponentType, type ReactNode } from "react";
import { beforeEach, expect, it, vi } from "vitest";
import { api } from "@/lib/api-client";
import { FilterBar } from "@/components/filter-bar/filter-bar";
import { SegmentedChoice } from "@/components/segmented-choice";
import { renderHook, stubLocalStorage } from "../../../../../test/render-hook";
import { FlatView } from "../flat-view";
import { GroupedView } from "../grouped-view";
import { ModelDialog } from "../model-dialog";
import UpstreamPage from "../page";
import { model } from "./model-fixture";

vi.mock("@/lib/api-client", () => ({
  api: { listUpstream: vi.fn(), listModelsPage: vi.fn(), updateModel: vi.fn() },
}));
vi.mock("@/hooks/use-mobile", () => ({ useIsMobile: () => false }));
vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({ isDemo: () => false, isAdmin: () => false }),
}));
vi.mock("@/lib/i18n", () => {
  const t = (key: string) => key;
  return { useT: () => t, useI18n: () => ({ t, locale: "zh" }) };
});

// 仅读取页面实际交给列表和视图切换控件的回调，无需浏览器 DOM。
function propsOf<P>(tree: ReactNode, component: ComponentType<P>) {
  let props: P | undefined;
  function visit(children: ReactNode) {
    Children.forEach(children, (child) => {
      if (!isValidElement<{ children?: ReactNode }>(child)) return;
      if (child.type === component) props = child.props as P;
      else visit(child.props.children);
    });
  }
  visit(tree);
  if (!props) throw new Error("找不到页面组件 " + component.name);
  return props;
}

beforeEach(() => {
  vi.clearAllMocks();
  const pageInfo = { page: 1, pageSize: 10, total: 1 };
  vi.mocked(api.listModelsPage).mockResolvedValue({ error: null, items: [model], pageInfo });
  vi.mocked(api.listUpstream).mockResolvedValue({
    error: null,
    pageInfo,
    modelTotal: 1,
    groups: [
      {
        endpoint: {
          id: 1,
          name: "test",
          openaiBaseURL: "",
          anthropicBaseURL: "",
          googleBaseURL: "",
          maskedAPIKey: "",
          authType: "api_key",
          visibility: "private",
          supportOpenAIChatCompletion: true,
          supportOpenAIResponse: false,
          supportAnthropicMessage: false,
          supportGoogleInteraction: false,
          supportOpenAIDecision: false,
          createdAt: "",
          updatedAt: "",
        },
        models: [model],
        modelCount: 1,
      },
    ],
  });
});

it("分组保存期间切换到平铺并修改关键词，保存成功只刷新当前条件", async () => {
  stubLocalStorage();
  const patch = Promise.withResolvers<Awaited<ReturnType<typeof api.updateModel>>>();
  vi.mocked(api.updateModel).mockReturnValueOnce(patch.promise);
  const page = await renderHook(UpstreamPage);
  await act(async () => propsOf(page.current, GroupedView).onEditModel(model));
  await act(async () => {
    propsOf(page.current, ModelDialog).onSave();
  });
  await act(async () => propsOf(page.current, SegmentedChoice).onValueChange("flat"));
  await act(async () => propsOf(page.current, FilterBar).addToken({ key: null, value: "changed" }));
  await act(async () => patch.resolve({ auditCount: 0, sessionCount: 0, messageCount: 0 }));
  expect(api.listUpstream).toHaveBeenCalledTimes(1);
  expect(vi.mocked(api.listModelsPage).mock.calls.map(([p]) => p.query)).toEqual([
    undefined,
    "changed",
    "changed",
  ]);
});

it.each([
  ["flat", "grouped"],
  ["grouped", "flat"],
  ["grouped", "grouped"],
] as const)("慢启停从 %s 到 %s，只刷新完成时的活动列表，保留同页乐观更新", async (from, to) => {
  const storage = stubLocalStorage();
  storage.set("dashboard.upstream.view", JSON.stringify(from));
  const patch = Promise.withResolvers<Awaited<ReturnType<typeof api.updateModel>>>();
  vi.mocked(api.updateModel).mockReturnValueOnce(patch.promise);
  const page = await renderHook(UpstreamPage);
  await act(async () => {
    if (from === "flat") propsOf(page.current, FlatView).onToggleEnabled(model);
    else propsOf(page.current, GroupedView).onToggleEnabled(model);
  });
  if (from !== to) {
    await act(async () => propsOf(page.current, SegmentedChoice).onValueChange(to));
  }
  expect(api.updateModel).toHaveBeenCalledWith(model.id, { enabled: false });
  await act(async () => patch.resolve({ auditCount: 0, sessionCount: 0, messageCount: 0 }));
  if (from === to) {
    expect(propsOf(page.current, GroupedView).groups[0].models[0].enabled).toBe(false);
    expect(api.listUpstream).toHaveBeenCalledTimes(1);
    expect(api.listModelsPage).not.toHaveBeenCalled();
  } else {
    expect(api.listUpstream).toHaveBeenCalledTimes(to === "grouped" ? 2 : 1);
    expect(api.listModelsPage).toHaveBeenCalledTimes(to === "flat" ? 2 : 1);
  }
});
