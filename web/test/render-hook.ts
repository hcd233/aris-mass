import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { onTestFinished, vi } from "vitest";

export function stubLocalStorage() {
  const storage = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
    removeItem: (key: string) => storage.delete(key),
  });
  return storage;
}

// 探针不渲染 DOM，只需给 React 根节点提供事件目标。
export async function renderHook<T>(useHook: () => T) {
  const container = Object.assign(new EventTarget(), {
    nodeType: 1,
    nodeName: "DIV",
    tagName: "DIV",
    ownerDocument: Object.assign(new EventTarget(), { nodeType: 9, activeElement: null }),
  });
  vi.stubGlobal("window", { HTMLIFrameElement: class {} });
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const root = createRoot(container as unknown as Element);
  onTestFinished(async () => {
    await act(() => root.unmount());
    vi.unstubAllGlobals();
  });

  let current!: T;
  function Probe() {
    current = useHook();
    return null;
  }
  const rerender = () => act(async () => root.render(createElement(Probe)));
  await rerender();
  return {
    get current() {
      return current;
    },
    rerender,
  };
}
