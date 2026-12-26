import { Activity, act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Composer } from "@/components/playground/composer";
import { SessionSidebar } from "@/components/playground/session-sidebar";
import { stubLocalStorage } from "../../../../../test/render-hook";
import Playground from "../page";
import {
  saveSessions,
  newSession,
  PARAMS_STORAGE_KEY,
  SESSIONS_STORAGE_KEY,
} from "../playground-logic";

let userId = 1;
vi.mock("@/lib/auth-context", () => ({
  useAuth: () => ({ user: { id: userId }, isAdmin: () => false }),
}));
vi.mock("@/lib/i18n", () => {
  const t = (key: string) => key;
  return { useT: () => t };
});
vi.mock("@/lib/api-client", () => ({
  api: { listModelsPage: async () => ({ items: [] }), listAPIKeys: async () => ({ keys: [] }) },
}));
vi.mock("@/components/permission-guard", () => ({
  PermissionGuard: ({ children }: React.PropsWithChildren) => children,
}));
vi.mock("@/components/playground/composer", () => ({ Composer: vi.fn(() => null) }));
vi.mock("@/components/playground/session-sidebar", () => ({ SessionSidebar: vi.fn(() => null) }));
vi.mock("@/components/playground/conversation-view", () => ({ ConversationView: () => null }));
vi.mock("@/components/page-header", () => ({ PageHeader: () => null }));
vi.mock("@/components/ui/button", () => ({ Button: () => null }));
vi.mock("@/components/ui/sheet", () => ({
  Sheet: () => null,
  SheetHeader: () => null,
  SheetTitle: () => null,
  SheetContent: () => null,
}));

const sidebar = () => vi.mocked(SessionSidebar).mock.lastCall![0];
const composer = () => vi.mocked(Composer).mock.lastCall![0];
let root: ReturnType<typeof createRoot>;
beforeEach(() => {
  vi.clearAllMocks();
  stubLocalStorage();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("window", { HTMLIFrameElement: class {} });
  const doc = Object.assign(new EventTarget(), {
    nodeType: 9,
    defaultView: window,
    createElement: element,
  });
  function element(tag: string): Element {
    return Object.assign(new EventTarget(), {
      tagName: tag.toUpperCase(),
      nodeType: 1,
      ownerDocument: doc,
      style: {},
      appendChild() {},
      removeChild() {},
      setAttribute() {},
    }) as unknown as Element;
  }
  root = createRoot(element("div"));
});
afterEach(async () => {
  await act(() => root.unmount());
  vi.unstubAllGlobals();
});
function show(id: number, mode: "visible" | "hidden" = "visible") {
  userId = id;
  return act(() =>
    root.render(
      <Activity key={id} mode={mode}>
        <Playground />
      </Activity>,
    ),
  );
}

it("旧会话无编号仍能加载，新会话错误保留本轮编号", async () => {
  const session = newSession();
  const traceId = "11111111-1111-4111-8111-111111111111";
  session.messages = [{ message: "legacy" }, { message: "offline", traceId }].map((error, i) => ({
    id: String(i),
    role: "assistant",
    content: "",
    meta: { model: "model", totalMs: 1, error },
  }));
  saveSessions(1, [session]);
  await show(1);
  expect(sidebar().sessions[0].messages.map((m) => m.meta?.error?.traceId)).toEqual([
    undefined,
    traceId,
  ]);
});

it("不接管或删除无归属的历史记录，也不在账号间复用会话和模型偏好", async () => {
  const legacy = JSON.stringify({ version: 1, sessions: [{ ...newSession(), title: "legacy" }] });
  const params = JSON.stringify({ model: "legacy-model" });
  localStorage.setItem(SESSIONS_STORAGE_KEY, legacy);
  localStorage.setItem(PARAMS_STORAGE_KEY, params);
  await show(1);
  expect(sidebar().sessions[0].title).toBe("");
  expect(composer().params.model).toBe("");
  await act(() => sidebar().onRename(sidebar().sessions[0].id, "first-only"));
  await act(() => composer().onParamsChange({ model: "first-model" }));
  await show(2);
  expect(sidebar().sessions[0].title).toBe("");
  expect(composer().params.model).toBe("");
  await show(1);
  expect(sidebar().sessions[0].title).toBe("first-only");
  expect(composer().params.model).toBe("first-model");
  expect(localStorage.getItem(SESSIONS_STORAGE_KEY)).toBe(legacy);
  expect(localStorage.getItem(PARAMS_STORAGE_KEY)).toBe(params);
});

it("同账号 Activity 恢复不把草稿所在的非首条会话切回首条", async () => {
  await show(1);
  const original = sidebar().sessions[0].id;
  await act(() => sidebar().onNew());
  expect(sidebar().sessions[0].id).not.toBe(original);
  await act(() => sidebar().onSelect(original));
  await show(1, "hidden");
  await show(1);
  expect(sidebar().activeId).toBe(original);
});
