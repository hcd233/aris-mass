import { act, Children, isValidElement, type ComponentType, type ReactNode } from "react";
import { beforeEach, expect, it, vi } from "vitest";
import { api } from "@/lib/api-client";
import { DeleteConfirmDialog } from "@/components/delete-confirm-dialog";
import { FilterBar } from "@/components/filter-bar/filter-bar";
import { SegmentedChoice } from "@/components/segmented-choice";
import { renderHook, stubLocalStorage } from "../../../../../test/render-hook";
import { FlatView } from "../flat-view";
import { GroupedView } from "../grouped-view";
import { ModelDialog } from "../model-dialog";
import UpstreamPage from "../page";
import { model } from "./model-fixture";

vi.mock("@/lib/api-client", () => ({
  api: {
    listUpstream: vi.fn(),
    listModelsPage: vi.fn(),
    updateModel: vi.fn(),
    deleteModel: vi.fn(),
    deleteEndpoint: vi.fn(),
  },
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
function propsOf<P>(tree: ReactNode, component: ComponentType<P>, occurrence = 0) {
  const found: P[] = [];
  function visit(children: ReactNode) {
    Children.forEach(children, (child) => {
      if (!isValidElement<{ children?: ReactNode }>(child)) return;
      if (child.type === component) found.push(child.props as P);
      else visit(child.props.children);
    });
  }
  visit(tree);
  const props = found[occurrence];
  if (!props) throw new Error("找不到页面组件 " + component.name);
  return props;
}

const deletingModel = { ...model, id: model.id + 1, alias: "deleted" };

beforeEach(() => {
  vi.clearAllMocks();
  const pageInfo = { page: 1, pageSize: 10, total: 1 };
  vi.mocked(api.listModelsPage).mockResolvedValue({ error: null, items: [model], pageInfo });
  vi.mocked(api.listUpstream).mockResolvedValue({
    error: null,
    pageInfo,
    modelTotal: 2,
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
        models: [model, deletingModel],
        modelCount: 2,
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

it("删除模型后切换同组另一模型，迟到的列表不覆盖已成功的启停", async () => {
  stubLocalStorage();
  const page = await renderHook(UpstreamPage);
  const old = propsOf(page.current, GroupedView).groups[0];
  const reloading = Promise.withResolvers<Awaited<ReturnType<typeof api.listUpstream>>>();
  vi.mocked(api.listUpstream).mockReturnValueOnce(reloading.promise);
  vi.mocked(api.deleteModel).mockResolvedValueOnce(undefined);
  vi.mocked(api.updateModel).mockResolvedValueOnce({
    auditCount: 0,
    sessionCount: 0,
    messageCount: 0,
  });
  await act(async () => propsOf(page.current, GroupedView).onDeleteModel(deletingModel));
  await act(async () => {
    await propsOf(page.current, DeleteConfirmDialog, 1).onConfirm();
  });
  await act(async () => propsOf(page.current, GroupedView).onToggleEnabled(model));
  await act(async () =>
    reloading.resolve({
      error: null,
      pageInfo: { page: 1, pageSize: 10, total: 1 },
      modelTotal: 1,
      groups: [{ ...old, models: [model], modelCount: 1 }],
    }),
  );
  expect(propsOf(page.current, GroupedView).groups[0].models).toEqual([
    { ...model, enabled: false },
  ]);
});

it("启停在删除之后才完成，补刷也不卸载模型表格", async () => {
  stubLocalStorage();
  const page = await renderHook(UpstreamPage);
  const write = Promise.withResolvers<Awaited<ReturnType<typeof api.updateModel>>>();
  const refresh = Promise.withResolvers<Awaited<ReturnType<typeof api.listUpstream>>>();
  vi.mocked(api.updateModel).mockReturnValueOnce(write.promise);
  const old = propsOf(page.current, GroupedView).groups[0];
  vi.mocked(api.listUpstream)
    .mockResolvedValueOnce({
      error: null,
      pageInfo: { page: 1, pageSize: 10, total: 1 },
      modelTotal: 1,
      groups: [{ ...old, models: [model], modelCount: 1 }],
    })
    .mockReturnValue(refresh.promise);
  await act(async () => propsOf(page.current, GroupedView).onToggleEnabled(model));
  await act(async () => propsOf(page.current, GroupedView).onDeleteModel(deletingModel));
  await act(async () => {
    await propsOf(page.current, DeleteConfirmDialog, 1).onConfirm();
  });
  expect(propsOf(page.current, GroupedView).groups[0].models).toEqual([
    { ...model, enabled: false },
  ]);
  await act(async () => write.resolve({ auditCount: 0, sessionCount: 0, messageCount: 0 }));
  expect(propsOf(page.current, GroupedView).groups[0].models[0].enabled).toBe(false);
  await act(async () =>
    refresh.resolve({
      error: null,
      pageInfo: { page: 1, pageSize: 10, total: 0 },
      modelTotal: 0,
      groups: [],
    }),
  );
});

it("删除模型后静默刷新，刷新在途时列表不被骨架屏替换", async () => {
  stubLocalStorage();
  const deleting = Promise.withResolvers<void>();
  const reloading = Promise.withResolvers<Awaited<ReturnType<typeof api.listUpstream>>>();
  vi.mocked(api.deleteModel).mockReturnValueOnce(deleting.promise);
  const page = await renderHook(UpstreamPage);
  vi.mocked(api.listUpstream).mockReturnValueOnce(reloading.promise);

  await act(async () => propsOf(page.current, GroupedView).onDeleteModel(model));
  await act(async () => {
    void propsOf(page.current, DeleteConfirmDialog, 1).onConfirm();
  });
  await act(async () => deleting.resolve());

  expect(api.deleteModel).toHaveBeenCalledWith(model.id);
  expect(propsOf(page.current, GroupedView).groups[0].models[0].alias).toBe(model.alias);
  await act(async () =>
    reloading.resolve({
      error: null,
      pageInfo: { page: 1, pageSize: 10, total: 0 },
      modelTotal: 0,
      groups: [],
    }),
  );
  expect(api.listUpstream).toHaveBeenCalledTimes(2);
});

it("删除端点后静默刷新，刷新在途时列表不被骨架屏替换", async () => {
  stubLocalStorage();
  const deleting = Promise.withResolvers<void>();
  const reloading = Promise.withResolvers<Awaited<ReturnType<typeof api.listUpstream>>>();
  vi.mocked(api.deleteEndpoint).mockReturnValueOnce(deleting.promise);
  const page = await renderHook(UpstreamPage);
  vi.mocked(api.listUpstream).mockReturnValueOnce(reloading.promise);

  await act(async () =>
    propsOf(page.current, GroupedView).onDeleteEndpoint({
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
    }),
  );
  await act(async () => {
    void propsOf(page.current, DeleteConfirmDialog, 0).onConfirm();
  });
  await act(async () => deleting.resolve());

  expect(api.deleteEndpoint).toHaveBeenCalledWith(1);
  expect(propsOf(page.current, GroupedView).groups).toHaveLength(1);
  await act(async () =>
    reloading.resolve({
      error: null,
      pageInfo: { page: 1, pageSize: 10, total: 0 },
      modelTotal: 0,
      groups: [],
    }),
  );
  expect(api.listUpstream).toHaveBeenCalledTimes(2);
});
