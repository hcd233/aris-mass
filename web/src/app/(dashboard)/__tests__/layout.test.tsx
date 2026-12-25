import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, onTestFinished, vi } from "vitest";
import { stubLocalStorage } from "../../../../test/render-hook";
import { NavIndicator } from "@/components/motion/nav-indicator";
import DashboardLayout from "../layout";

vi.mock("next/navigation", () => ({ usePathname: () => "/sessions/" }));
vi.mock("@/hooks/use-mobile", () => ({ useIsMobile: () => true }));
vi.mock("@/lib/i18n", () => ({ useT: () => (key: string) => key }));
vi.mock("@/lib/motion/tier-store", () => ({ useMotionTier: () => "still" }));
vi.mock("@/components/permission-guard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/components/nav-command-palette", () => ({
  NavCommandPalette: () => null,
  NavSearchButton: () => null,
}));

// 仅截取按钮与抽屉边界；DashboardLayout、Sidebar、状态和快捷键都走实际实现。
let toggle: () => void;
let sheet: { open: boolean; onOpenChange: (open: boolean) => void };
vi.mock("@/components/ui/button", () => ({
  Button: (props: { "aria-label": string; onClick: () => void }) => {
    if (props["aria-label"] === "layout.sidebar_toggle") toggle = props.onClick;
    return null;
  },
}));
vi.mock("@/components/ui/sheet", async (original) => ({
  ...(await original<typeof import("@/components/ui/sheet")>()),
  Sheet: (props: typeof sheet) => {
    sheet = props;
    return null;
  },
}));

// 与 permission-guard-session 测试相同，仅提供 React 挂载与写入样式所需的宿主。
function mountPoint() {
  stubLocalStorage();
  vi.stubGlobal("window", Object.assign(new EventTarget(), { HTMLIFrameElement: class {} }));
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("cancelAnimationFrame", vi.fn());
  const doc = Object.assign(new EventTarget(), {
    nodeType: 9,
    defaultView: window,
    documentElement: { dataset: { theme: "anthropic" } },
  });
  function element(tag: string) {
    return Object.assign(new EventTarget(), {
      nodeType: 1,
      tagName: tag.toUpperCase(),
      ownerDocument: doc,
      dataset: {},
      style: { setProperty() {}, transform: "", height: "" },
      className: "",
      setAttribute(key: string, value: string) {
        if (key === "class") this.className = value;
      },
      removeAttribute() {},
      appendChild() {},
      removeChild() {},
    });
  }
  vi.stubGlobal("document", Object.assign(doc, { createElement: element }));
  const container = element("div");
  const root = createRoot(container as unknown as Element);
  onTestFinished(async () => {
    await act(() => root.unmount());
    vi.unstubAllGlobals();
  });
  return { container, root };
}

it("移动顶栏打开侧栏，关闭抽屉会同步更新快捷键使用的移动状态", async () => {
  const { root } = mountPoint();
  await act(() => root.render(<DashboardLayout>{null}</DashboardLayout>));
  expect(sheet.open).toBe(false);
  await act(() => toggle());
  expect(sheet.open).toBe(true);
  await act(() => sheet.onOpenChange(false));
  expect(sheet.open).toBe(false);
  await act(() => {
    window.dispatchEvent(Object.assign(new Event("keydown"), { key: "b", ctrlKey: true }));
  });
  expect(sheet.open).toBe(true);
  expect(localStorage.getItem("sidebar-collapsed")).toBeNull();
});

it("高亮落在嵌套行的布局位置，不带入首帧 translateY(8px)", async () => {
  const { root, container } = mountPoint();
  const row = {
    offsetParent: { offsetParent: container, offsetTop: 48 },
    offsetTop: 12,
    offsetHeight: 32,
    getBoundingClientRect: () => ({ top: 168, height: 32 }),
  };
  const children: (typeof container)[] = [];
  Object.assign(container, {
    querySelector: () => row,
    getBoundingClientRect: () => ({ top: 100 }),
    appendChild(node: typeof container) {
      children.push(Object.assign(node, { parentElement: container }));
    },
  });
  await act(() => root.render(<NavIndicator layoutKey="sessions" />));
  const marker = children.find((el) => el.className === "nav-indicator");
  expect(marker?.style.transform).toMatch(/^translateY\(60(?:\.0+)?px\)$/);
  expect(marker?.style.height).toMatch(/^32(?:\.0+)?px$/);
});
